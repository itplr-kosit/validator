package org.kosit.schematron.resolve;

import java.io.Reader;
import java.net.URI;
import java.util.Objects;
import java.util.Set;

import javax.xml.transform.Source;
import javax.xml.transform.dom.DOMSource;
import javax.xml.transform.sax.SAXSource;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.kosit.base.xml.HardenedXmlReader;

import net.sf.saxon.Configuration;
import net.sf.saxon.lib.AugmentedSource;
import net.sf.saxon.lib.DirectResourceResolver;
import net.sf.saxon.lib.ResourceRequest;
import net.sf.saxon.lib.ResourceResolver;
import net.sf.saxon.lib.UnparsedTextURIResolver;
import net.sf.saxon.om.NodeInfo;
import net.sf.saxon.s9api.Processor;
import net.sf.saxon.trans.XPathException;

/**
 * Resolver that leaves the decision what may be read to the resolver it wraps - and, where it has no answer, to the
 * resolution of the Saxon configuration, with its restrictions like {@code Feature.ALLOWED_PROTOCOLS} - and makes sure
 * that every XML document and stylesheet it hands to Saxon is parsed with a {@link HardenedXmlReader}, see
 * {@link HardenedXmlReader#harden(Source)}.
 * <p>
 * It is set wherever a rule file or a module it includes is parsed: on the XSLT compiler, on the transformers of the
 * ISO compiler and on the transformers that run a rule set. It never lets the configuration parse a document itself, so
 * a request that nothing resolves is rejected. A request that is not for XML, like one of <code>unparsed-text()</code>,
 * is left to the wrapped resolver.
 * </p>
 *
 * @author Andreas Schmitz
 */
public final class HardeningResourceResolver implements ResourceResolver, UnparsedTextURIResolver {

    private static final Set<String> XML_NATURES = Set.of(ResourceRequest.XML_NATURE, ResourceRequest.XSLT_NATURE);

    private final @Nullable ResourceResolver delegate;

    private final Configuration configuration;

    /**
     * @param delegate the resolver that decides what may be read, or <code>null</code> for the resolution of the
     *            configuration
     * @param configuration the configuration whose resolution answers what the delegate does not. May not be
     *            <code>null</code>.
     */
    public HardeningResourceResolver(final @Nullable ResourceResolver delegate, final @NonNull Configuration configuration) {
        this.delegate = delegate;
        this.configuration = Objects.requireNonNull(configuration, "configuration");
    }

    /**
     * @param delegate the resolver that decides what may be read, or <code>null</code> for the resolution of the
     *            configuration
     * @param processor the processor whose configuration answers what the delegate does not. May not be
     *            <code>null</code>.
     * @return the resolver. Never <code>null</code>.
     */
    public static @NonNull HardeningResourceResolver of(final @Nullable ResourceResolver delegate, final @NonNull Processor processor) {
        return new HardeningResourceResolver(delegate, processor.getUnderlyingConfiguration());
    }

    @Override
    public @Nullable Source resolve(final @NonNull ResourceRequest request) throws XPathException {
        final Source source = this.delegate != null ? this.delegate.resolve(request) : null;
        if (request.nature != null && !XML_NATURES.contains(request.nature)) {
            return source;
        }
        final Source resolved = source != null ? source : resolveByConfiguration(request);
        if (resolved == null) {
            throw new XPathException("The resource " + request.uri + " can not be resolved");
        }
        return harden(resolved);
    }

    /**
     * Hardens a resolved source. An {@link AugmentedSource} - the direct resolution of Saxon returns one, with the reader
     * of the configuration - is unwrapped first. Only a source parsed with the hardened reader or already parsed passes,
     * anything else is rejected.
     */
    private static Source harden(final Source resolved) throws XPathException {
        Source source = resolved;
        while (source instanceof final AugmentedSource augmented) {
            source = augmented.getContainedSource();
        }
        final Source hardened = HardenedXmlReader.harden(source);
        if (hardened instanceof SAXSource || hardened instanceof DOMSource || hardened instanceof NodeInfo) {
            return hardened;
        }
        throw new XPathException("The resource " + hardened.getSystemId() + " can not be parsed with the hardened reader");
    }

    /**
     * The resolution the configuration would apply itself, without parsing: its own resolver, if it has one, then the
     * direct resolution of Saxon, which applies the allowed protocols.
     */
    private @Nullable Source resolveByConfiguration(final ResourceRequest request) throws XPathException {
        final ResourceResolver configured = this.configuration.getResourceResolver();
        // another hardening resolver as the one of the configuration would wrap this one and never end
        if (configured != null && !(configured instanceof HardeningResourceResolver)) {
            final Source source = configured.resolve(request);
            if (source != null) {
                return source;
            }
        }
        return new DirectResourceResolver(this.configuration).resolve(request);
    }

    // from UnparsedTextURIResolver: text has no DOCTYPE, so the wrapped resolver decides alone
    @Override
    public Reader resolve(final URI absoluteURI, final String encoding, final Configuration config) throws XPathException {
        if (this.delegate instanceof final UnparsedTextURIResolver textResolver) {
            return textResolver.resolve(absoluteURI, encoding, config);
        }
        return ConfiguredTextResolver.of(config, this).resolve(absoluteURI, encoding, config);
    }
}
