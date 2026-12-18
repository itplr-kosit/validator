package org.kosit.schematron.resolve;

import org.jspecify.annotations.NonNull;

import net.sf.saxon.Configuration;
import net.sf.saxon.lib.StandardUnparsedTextResolver;
import net.sf.saxon.lib.UnparsedTextURIResolver;

/**
 * The resolver for <code>unparsed-text()</code> that a confining resolver of this package reads with, once it has
 * admitted a resource: the one of the configuration, so that a configuration that refuses all text still does.
 *
 * @author Andreas Schmitz
 */
final class ConfiguredTextResolver {

    private ConfiguredTextResolver() {
        // static helper
    }

    /**
     * @param config the configuration of the running rule set. May not be <code>null</code>.
     * @param self the confining resolver asking, which may be the one of the configuration itself
     * @return the resolver of the configuration, or the standard one if the configuration has none or uses the asking
     *         resolver itself. Never <code>null</code>.
     */
    static @NonNull UnparsedTextURIResolver of(final @NonNull Configuration config, final @NonNull UnparsedTextURIResolver self) {
        final UnparsedTextURIResolver configured = config.getUnparsedTextURIResolver();
        return configured == null || configured == self ? new StandardUnparsedTextResolver() : configured;
    }
}
