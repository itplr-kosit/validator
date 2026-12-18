package org.kosit.schematron.resolve;

import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.net.URL;
import java.util.Objects;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.w3c.dom.ls.LSInput;
import org.w3c.dom.ls.LSResourceResolver;

/**
 * {@link LSResourceResolver} that can load objects relative to a base path from the application's classpath.
 *
 * @author Andreas Penski
 */
public class ClassPathResourceResolver implements LSResourceResolver {

    private static final Logger LOGGER = LoggerFactory.getLogger(ClassPathResourceResolver.class);

    private final URI base;

    /**
     * Instantiates a new resolver with the given base path.
     *
     * @param basePath the base path
     */
    public ClassPathResourceResolver(final String basePath) {
        Objects.requireNonNull(basePath);
        if (!basePath.startsWith("/")) {
            throw new IllegalArgumentException("Base path must start with a slash");
        }
        this.base = URI.create(basePath + (basePath.endsWith("/") == basePath.length() > 1 ? "" : "/"));
    }

    public ClassPathResourceResolver(final URI jarUri) {
        this.base = jarUri;
    }

    @Override
    public LSInput resolveResource(final String type, final String namespaceURI, final String publicId, final String systemId,
            final String baseURI) {
        final URI resolved = RelativeUriResolver.resolve(URI.create(systemId), this.base);
        if (resolved != null) {
            try {
                final URL resource = resolved.isAbsolute() ? resolved.toURL()
                        : ClassPathResourceResolver.class.getResource(resolved.toASCIIString());
                final LSInputImpl input = new LSInputImpl(publicId, systemId, resolved.toASCIIString());
                // intentionally not closed, since xml stack wants it open upon return
                final InputStream in = resource.openStream();
                input.setByteStream(in);
                return input;
            } catch (final IOException e) {
                LOGGER.error("Error loading schema resource from {}", resolved, e);
            }
        }
        // not found
        return null;
    }
}
