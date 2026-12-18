package org.kosit.schematron.resolve;

import java.io.Reader;
import java.net.URI;

import javax.xml.transform.Source;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.kosit.base.uri.UriHelper;

import net.sf.saxon.Configuration;
import net.sf.saxon.lib.ResourceRequest;
import net.sf.saxon.lib.ResourceResolver;
import net.sf.saxon.lib.UnparsedTextURIResolver;
import net.sf.saxon.trans.XPathException;

/**
 * {@link ResourceResolver} for a running rule set in the resolving mode {@link ResolvingMode#STRICT_LOCAL}:
 * <code>document()</code> and <code>unparsed-text()</code> may read any local file, also inside a local archive, but
 * nothing else - no network.
 * <p>
 * A local file is handed back to the standard resolution of Saxon, anything else is rejected.
 * </p>
 *
 * @author Andreas Schmitz
 */
public final class LocalResourceResolver implements ResourceResolver, UnparsedTextURIResolver {

    private static final String SCHEME_FILE = "file";

    @Override
    public @Nullable Source resolve(final @NonNull ResourceRequest request) throws XPathException {
        final URI uri = absoluteUri(request);
        if (uri != null && isLocal(uri)) {
            // null hands the request back to the standard resolution
            return null;
        }
        throw new XPathException("The resource " + (uri != null ? uri : request.relativeUri) + " is not a local file");
    }

    @Override
    public Reader resolve(final URI absoluteURI, final String encoding, final Configuration config) throws XPathException {
        if (absoluteURI != null && isLocal(absoluteURI)) {
            return ConfiguredTextResolver.of(config, this).resolve(absoluteURI, encoding, config);
        }
        throw new XPathException("The resource " + absoluteURI + " is not a local file");
    }

    private static @Nullable URI absoluteUri(final ResourceRequest request) {
        try {
            if (request.uri != null) {
                return URI.create(request.uri);
            }
            if (request.relativeUri != null && request.baseUri != null) {
                return UriHelper.resolve(URI.create(request.baseUri), request.relativeUri, true);
            }
            return request.relativeUri != null ? URI.create(request.relativeUri) : null;
        } catch (final IllegalArgumentException e) {
            return null;
        }
    }

    private static boolean isLocal(final URI uri) {
        final URI target = UriHelper.isArchiveUri(uri) ? UriHelper.getHierarchicalUri(uri) : uri;
        if (!target.isAbsolute() || !SCHEME_FILE.equalsIgnoreCase(target.getScheme())
                || target.getRawAuthority() != null && !target.getRawAuthority().isEmpty() || target.getPath() == null) {
            return false;
        }
        // a path starting with two slashes or backslashes addresses a share on the network - judged on the decoded
        // path, because the JDK decodes it before it opens the file, so file:/%2F%2Fserver/share/ is one as well
        final String path = target.getPath().replace('\\', '/');
        return !path.startsWith("//");
    }
}
