package org.kosit.schematron;

import java.util.Objects;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;

import net.sf.saxon.lib.ResourceResolver;
import net.sf.saxon.lib.UnparsedTextURIResolver;
import net.sf.saxon.s9api.XsltExecutable;
import net.sf.saxon.s9api.XsltTransformer;

/**
 * A compiled XSLT rule set - a transpiled Schematron or an XSLT that was transpiled ahead of time - together with the
 * resource resolver of the repository it was loaded from.
 * <p>
 * The resolver confines what the rule set reads while it runs, e.g. through <code>document()</code>. It travels with
 * the rule set, because a scenario may use several repositories and the action applying the rules does not know them.
 * </p>
 *
 * @param executable the compiled rule set. May not be <code>null</code>.
 * @param resourceResolver the resolver to set on every transformer running the rule set, or <code>null</code> to keep
 *            the default of Saxon, as for {@link org.kosit.schematron.resolve.ResolvingMode#ALLOW_REMOTE} and for a
 *            rule set handed over compiled
 * @author Andreas Schmitz
 */
public record XsltRuleSet(@NonNull XsltExecutable executable, @Nullable ResourceResolver resourceResolver) {

    public XsltRuleSet {
        Objects.requireNonNull(executable, "executable");
    }

    /**
     * @return a new transformer for one run of the rule set, with the resource resolver set if there is one. Never
     *         <code>null</code>.
     */
    public @NonNull XsltTransformer load() {
        final XsltTransformer transformer = this.executable.load();
        if (this.resourceResolver != null) {
            transformer.setResourceResolver(this.resourceResolver);
            // unparsed-text(), unparsed-text-lines() and json-doc() ask a resolver of their own
            if (this.resourceResolver instanceof final UnparsedTextURIResolver textResolver) {
                transformer.setUnparsedTextResolver(textResolver);
            }
        }
        return transformer;
    }

    /**
     * @param compilation a compiled rule set: an {@link XsltRuleSet}, or an {@link XsltExecutable} that was handed over
     *            compiled and runs without a resolver
     * @return the rule set. Never <code>null</code>.
     * @throws IllegalArgumentException for anything else
     */
    public static @NonNull XsltRuleSet of(final Object compilation) {
        if (compilation instanceof final XsltRuleSet ruleSet) {
            return ruleSet;
        }
        if (compilation instanceof final XsltExecutable executable) {
            return new XsltRuleSet(executable, null);
        }
        throw new IllegalArgumentException("Not a compiled XSLT rule set: " + compilation);
    }
}
