package org.kosit.schematron.resolve;

import java.io.IOException;
import java.io.Reader;
import java.net.URI;
import java.nio.charset.StandardCharsets;

import javax.xml.XMLConstants;
import javax.xml.transform.Source;
import javax.xml.transform.TransformerException;
import javax.xml.transform.URIResolver;
import javax.xml.transform.stream.StreamSource;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.kosit.base.uri.UriHelper;
import org.w3c.dom.ls.LSInput;
import org.w3c.dom.ls.LSResourceResolver;

import net.sf.saxon.Configuration;
import net.sf.saxon.lib.ResourceRequest;
import net.sf.saxon.lib.ResourceResolver;
import net.sf.saxon.lib.StandardUnparsedTextResolver;
import net.sf.saxon.lib.UnparsedTextURIResolver;
import net.sf.saxon.trans.XPathException;

/**
 * {@link URIResolver} that resolves artifacts relative to a given base uri. The resolved URI must be resolving as child
 * e.g. the baseUri must be a parent of the resolved artifact, see {@link UriHelper#isInside(URI, URI, boolean)}. It
 * serves XSLT imports and includes, <code>document()</code>, <code>unparsed-text()</code> and the includes and imports
 * of XML Schemas.
 *
 * @author Andreas Penski
 */
public class RelativeUriResolver implements URIResolver, UnparsedTextURIResolver, ResourceResolver, LSResourceResolver {

    /** The printable ASCII characters a URI does not allow, see RFC 3986. */
    private static final String NOT_IN_URI = "\"<>\\^`{|}";

    /**
     * the base uri
     */
    private final URI baseUri;

    /**
     * whether artifacts within an archive base uri may be resolved
     */
    private final boolean resolveInArchive;

    /**
     * Resolves a relative uri, but not within an archive base uri - see {@link #resolve(URI, URI, boolean)}.
     *
     * @param href the uri to resolve
     * @param base the base uri
     * @return the resolved uri
     */
    public static URI resolve(final URI href, final URI base) {
        return resolve(href, base, false);
    }

    /**
     * Resolves a relative uri, optionally including uris within a jar file.
     *
     * @param href the uri to resolve
     * @param base the base uri
     * @param resolveInArchive <code>true</code> to resolve within an archive base uri like
     *            <code>jar:file:/some.jar!/repository/</code>, e.g. because the scenario configuration is shipped as a
     *            jar. Off by default, see {@link UriHelper#resolve(URI, URI, boolean)}
     * @return the resolved uri
     */
    public static URI resolve(final URI href, final URI base, final boolean resolveInArchive) {
        return UriHelper.resolve(base, href, resolveInArchive);
    }

    /**
     * Creates a new {@code RelativeUriResolver} instance that does not resolve within an archive base uri.
     *
     * @param baseUri the base uri
     */
    public RelativeUriResolver(final URI baseUri) {
        this(baseUri, false);
    }

    /**
     * Creates a new {@code RelativeUriResolver} instance.
     *
     * @param baseUri the base uri
     * @param resolveInArchive <code>true</code> to resolve within an archive base uri, see
     *            {@link #resolve(URI, URI, boolean)}
     */
    public RelativeUriResolver(final URI baseUri, final boolean resolveInArchive) {
        this.baseUri = baseUri;
        this.resolveInArchive = resolveInArchive;
    }

    @Override
    public Source resolve(final String href, final String base) throws TransformerException {
        return open(href, base);
    }

    private StreamSource open(final String href, final @Nullable String base) throws TransformerException {
        final URI resolved;
        try {
            // without a base the reference has to be absolute, otherwise it is not within the repository anyway
            resolved = base == null ? URI.create(href) : resolve(URI.create(href), URI.create(base), this.resolveInArchive);
        } catch (final IllegalArgumentException e) {
            throw new TransformerException("Can not resolve '" + href + "' against '" + base + "'", e);
        }
        if (UriHelper.isInside(this.baseUri, resolved, this.resolveInArchive)) {
            // open what was checked: without the dot segments, so a symbolic link in the repository can not take a
            // following ".." somewhere else
            final URI normalized = UriHelper.normalize(resolved);
            try {
                return new StreamSource(normalized.toURL().openStream(), normalized.toASCIIString());
            } catch (final IOException e) {
                throw new TransformerException("Can not resolve required '" + href + "'", e);
            }
        }
        throw new TransformerException("The resolved artifact " + resolved + " is not within the repository " + this.baseUri);
    }

    // from UnparsedTextURIResolver
    @Override
    public Reader resolve(final URI absoluteURI, final String encoding, final Configuration config) throws XPathException {
        if (UriHelper.isInside(this.baseUri, absoluteURI, this.resolveInArchive)) {
            // what is inside is read the way the configuration reads text, so a configuration that refuses all text
            // still does
            return ConfiguredTextResolver.of(config, this).resolve(UriHelper.normalize(absoluteURI), encoding, config);
        }
        throw new XPathException("The resolved artifact " + absoluteURI + " is not within the repository " + this.baseUri);
    }

    @Override
    public Source resolve(final @NonNull ResourceRequest request) throws XPathException {
        try {
            // a request may come with the absolute URI only
            return resolve(request.relativeUri != null ? request.relativeUri : request.uri, request.baseUri);
        } catch (final TransformerException e) {
            throw new XPathException(e);
        }
    }

    /**
     * Resolves the <code>schemaLocation</code> of an <code>xs:include</code>, <code>xs:import</code> or
     * <code>xs:redefine</code> within the repository. Anything outside of it is rejected with an exception, because a
     * <code>null</code> would let the {@link javax.xml.validation.SchemaFactory} fall back to its own resolution.
     * <p>
     * Only schema documents are answered. Any other request, like the external DTD of a schema document, is left to the
     * factory, because the JDK does not apply <code>accessExternalDTD</code> to what a resolver hands back.
     * </p>
     *
     * @return the schema document, or <code>null</code> for a request that is not for a schema document or for an
     *         <code>xs:import</code> without <code>schemaLocation</code>, which has nothing to load
     * @throws IllegalStateException if the schema document is not within the repository or can not be read
     */
    @Override
    public @Nullable LSInput resolveResource(final String type, final @Nullable String namespaceURI, final @Nullable String publicId,
            final @Nullable String systemId, final @Nullable String baseURI) {
        if (!XMLConstants.W3C_XML_SCHEMA_NS_URI.equals(type) || systemId == null) {
            return null;
        }
        try {
            final StreamSource source = open(escapeLocation(systemId), baseURI);
            final LSInputImpl input = new LSInputImpl(publicId, source.getSystemId(), baseURI);
            input.setByteStream(source.getInputStream());
            return input;
        } catch (final TransformerException e) {
            throw new IllegalStateException(e.getMessage(), e);
        }
    }

    /**
     * Turns a <code>schemaLocation</code> into a URI reference, much like the
     * {@link javax.xml.validation.SchemaFactory} does when it resolves one itself: a backslash becomes a slash, a path
     * with a drive letter like <code>C:/repo/a.xsd</code> becomes a <code>file:</code> URI, and a character a URI does
     * not allow, like a space or a non ASCII letter, is percent encoded as UTF-8. A <code>%</code> is kept, so an
     * already escaped location stays as it is. Unlike the factory a backslash becomes a slash on every system.
     *
     * @param location the location as written in the schema
     * @return the location as URI reference
     */
    private static @NonNull String escapeLocation(final @NonNull String location) {
        final String slashed = location.replace('\\', '/');
        final String path = slashed.length() > 2 && Character.isLetter(slashed.charAt(0)) && slashed.charAt(1) == ':'
                && slashed.charAt(2) == '/' ? "file:///" + slashed : slashed;
        final StringBuilder ret = new StringBuilder(path.length());
        for (final byte b : path.getBytes(StandardCharsets.UTF_8)) {
            final int c = b & 0xff;
            if (c <= 0x20 || c >= 0x7f || NOT_IN_URI.indexOf(c) >= 0) {
                ret.append('%').append(Character.toUpperCase(Character.forDigit(c >> 4, 16)))
                        .append(Character.toUpperCase(Character.forDigit(c & 0xf, 16)));
            } else {
                ret.append((char) c);
            }
        }
        return ret.toString();
    }

}
