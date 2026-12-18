package org.kosit.schematron.compiler;

import java.net.URI;
import java.util.List;
import java.util.Objects;

import javax.xml.transform.Source;
import javax.xml.transform.TransformerException;
import javax.xml.transform.URIResolver;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.kosit.base.uri.UriHelper;

import net.sf.saxon.lib.ResourceRequest;
import net.sf.saxon.lib.ResourceResolver;
import net.sf.saxon.trans.XPathException;

/**
 * Resolver for the transpilation of a Schematron to XSLT.
 * <p>
 * Two kinds of requests arrive while a Schematron is transpiled: those of the transpiler stylesheets themselves, which
 * import their own modules from the classpath, and those that a Schematron causes, like <code>sch:include</code> and
 * <code>sch:extends</code>. A request whose base URI and target both lie within the classpath location of the
 * transpiler stylesheets is passed to the standard resolution - the target too, because <code>xml:base</code> in a
 * Schematron can make the base URI of its own request look like one of the transpiler. Every other request goes to the
 * resolver of the repository, which rejects anything outside of it - also <code>jar:</code> and <code>classpath:</code>
 * targets. A request the repository resolver does not answer is rejected as well, so nothing falls back to the
 * resolution of the {@link javax.xml.transform.TransformerFactory}.
 * </p>
 *
 * @author Andreas Schmitz
 */
public final class TranspilationResolver implements URIResolver, ResourceResolver {

    private static final String SCHEME_CLASSPATH = "classpath";

    private final ResourceResolver repositoryResolver;

    private final @Nullable URIResolver standardResolver;

    private final List<URI> transpilerLocations;

    /**
     * @param repositoryResolver the resolver of the repository. May not be <code>null</code>.
     * @param standardResolver the resolver for the requests of the transpiler stylesheets when used as a
     *            {@link URIResolver}, or <code>null</code> to answer them with <code>null</code>, so that the standard
     *            resolution takes over
     * @param transpilerLocations the classpath folders of the transpiler stylesheets, like
     *            <code>classpath:/xslt/2.0/</code>. May not be <code>null</code>.
     */
    public TranspilationResolver(final @NonNull ResourceResolver repositoryResolver, final @Nullable URIResolver standardResolver,
            final @NonNull List<URI> transpilerLocations) {
        this.repositoryResolver = Objects.requireNonNull(repositoryResolver, "repositoryResolver");
        this.standardResolver = standardResolver;
        this.transpilerLocations = List.copyOf(transpilerLocations);
    }

    /**
     * @param stylesheet a transpiler stylesheet, like <code>classpath:/xslt/2.0/include.xsl</code>
     * @return the folder the stylesheet lies in, like <code>classpath:/xslt/2.0/</code>
     */
    public static @NonNull URI locationOf(final @NonNull String stylesheet) {
        return asHierarchical(URI.create(stylesheet)).resolve(".");
    }

    /**
     * The XML resolver used by SchXslt hands out a module imported by a transpiler stylesheet as
     * <code>classpath:xslt/2.0/compile/compile-2.0.xsl</code>, without the leading slash, which makes that URI opaque.
     */
    private static @NonNull URI asHierarchical(final @NonNull URI uri) {
        if (uri.isOpaque() && SCHEME_CLASSPATH.equalsIgnoreCase(uri.getScheme())) {
            return URI.create(SCHEME_CLASSPATH + ":/" + uri.getRawSchemeSpecificPart());
        }
        return uri;
    }

    /**
     * @return the target of a request of the transpiler stylesheets, absolute and hierarchical, or <code>null</code>
     *         for any other request
     */
    private @Nullable URI transpilerTarget(final @Nullable String href, final @Nullable String base) {
        if (href == null || base == null) {
            return null;
        }
        final URI baseUri;
        final URI target;
        try {
            baseUri = asHierarchical(URI.create(base));
            target = baseUri.resolve(asHierarchical(URI.create(href)));
        } catch (final IllegalArgumentException e) {
            return null;
        }
        return isInTranspilerLocation(baseUri) && isInTranspilerLocation(target) ? target : null;
    }

    /**
     * The standard resolution of Saxon resolves the request itself, which only matches the check if the href is
     * absolute or the base hierarchical; a relative href against the opaque form of a transpiler location goes to the
     * repository.
     */
    private static boolean resolvesAsChecked(final String href, final String base) {
        return URI.create(href).isAbsolute() || !URI.create(base).isOpaque();
    }

    private boolean isInTranspilerLocation(final @NonNull URI uri) {
        return SCHEME_CLASSPATH.equalsIgnoreCase(uri.getScheme())
                && this.transpilerLocations.stream().anyMatch(location -> UriHelper.isInside(location, uri, false));
    }

    private Source resolveInRepository(final ResourceRequest request) throws XPathException {
        final Source source = this.repositoryResolver.resolve(request);
        if (source == null) {
            throw new XPathException("The artifact " + request.relativeUri + " referenced from " + request.baseUri
                    + " can not be resolved within the repository");
        }
        return source;
    }

    @Override
    public Source resolve(final String href, final String base) throws TransformerException {
        final URI target = transpilerTarget(href, base);
        if (target != null && this.standardResolver != null) {
            // the standard resolver gets what was checked, and its null must not hand the request on: a relative href
            // against an opaque base would then be resolved against the working directory of the JVM
            final Source source = this.standardResolver.resolve(target.toString(), target.toString());
            if (source == null) {
                throw new TransformerException("The transpiler resource " + target + " cannot be found");
            }
            return source;
        }
        if (target != null && resolvesAsChecked(href, base)) {
            return null;
        }
        final ResourceRequest request = new ResourceRequest();
        request.relativeUri = href;
        request.baseUri = base;
        request.nature = ResourceRequest.XML_NATURE;
        try {
            request.uri = base == null ? href : URI.create(base).resolve(href).toString();
        } catch (final IllegalArgumentException e) {
            request.uri = href;
        }
        try {
            return resolveInRepository(request);
        } catch (final XPathException e) {
            throw new TransformerException(e.getMessage(), e);
        }
    }

    @Override
    public Source resolve(final @NonNull ResourceRequest request) throws XPathException {
        final String href = request.relativeUri != null ? request.relativeUri : request.uri;
        if (transpilerTarget(href, request.baseUri) != null && resolvesAsChecked(href, request.baseUri)) {
            // null hands the request back to the standard resolution
            return null;
        }
        return resolveInRepository(request);
    }
}
