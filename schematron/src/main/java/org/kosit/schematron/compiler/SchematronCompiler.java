package org.kosit.schematron.compiler;

import java.net.URI;
import java.util.function.Function;

import javax.xml.transform.Source;

import org.jspecify.annotations.Nullable;

import net.sf.saxon.lib.ResourceResolver;

/**
 * Strategy interface for compiling Schematron schemas into executable XSLT stylesheets.
 * <p>
 * Implementations encapsulate a specific Schematron processor (for example SchXslt) and transform a {@code .sch}
 * resource into an XSLT {@link Source} that can be compiled and executed by Saxon.
 * </p>
 *
 * <p>
 * Instances of this interface are typically discovered and managed by
 * {@link org.kosit.schematron.SchematronCompilerRegistry} and used by {@link org.kosit.schematron.ContentRepository} to
 * lazily compile and cache Schematron transformations.
 * </p>
 */
public interface SchematronCompiler {

    /** The namespace of ISO Schematron, the language every compiler reads. */
    String NS_SCHEMATRON = "http://purl.oclc.org/dsdl/schematron";

    /**
     * Returns the unique identifier of this compiler implementation.
     * <p>
     * The returned ID is used as a key in the {@code SchematronCompilerRegistry} and in configuration to select a
     * particular compiler (for example {@code "schxslt"} for the {@code SchXsltCompiler} implementation).
     * </p>
     *
     * @return a non-empty, stable identifier for this compiler implementation
     */
    String getId();

    /**
     * Compiles the given Schematron schema into an XSLT stylesheet.
     * <p>
     * The resulting {@link Source} represents an XSLT transformation that produces an SVRL report when applied to an
     * XML instance document with Saxon.
     * </p>
     *
     * <p>
     * The {@code rawResolver} callback is used to resolve the physical location of the Schematron resource within the
     * validator's content repository. Implementations must not cache the resolver itself, but may cache the compiled
     * XSLT {@link Source} for the given {@link URI}.
     * </p>
     *
     * @param schematronUri logical or physical URI of the Schematron schema to compile; usually relative to the
     *            configured content repository
     * @param rawResolver function that resolves the given {@link URI} to a {@link Source} representing the raw
     *            Schematron schema; must return a non-{@code null} {@link Source} or throw an appropriate exception if
     *            resolution fails
     *
     * @return a {@link Source} containing the compiled XSLT stylesheet
     *
     * @throws IllegalStateException if the Schematron resource cannot be resolved or if compilation fails for any
     *             reason
     */
    Source compileToXslt(URI schematronUri, Function<URI, Source> rawResolver);

    /**
     * Compiles the given Schematron schema into an XSLT stylesheet, with every file the Schematron references confined
     * to the repository, see {@link #compileToXslt(URI, Function)}.
     * <p>
     * A compiler that cannot confine those references does not have to implement this method: without repository
     * resolver it compiles as before, with one it fails, because its references might leave the repository.
     * </p>
     *
     * @param schematronUri logical or physical URI of the Schematron schema to compile
     * @param rawResolver function that resolves the given {@link URI} to the raw Schematron schema
     * @param repositoryResolver the resolver of the repository, which every file the Schematron references during the
     *            transpilation is resolved with - <code>sch:include</code>, <code>sch:extends</code> and
     *            <code>document()</code> - and which rejects anything outside of the repository. The modules of the
     *            transpiler itself are resolved as usual. May be {@code null} to resolve everything as usual, as for
     *            every resolving mode other than {@link org.kosit.schematron.resolve.ResolvingMode#STRICT_RELATIVE}.
     *
     * @return a {@link Source} containing the compiled XSLT stylesheet, with the URI of the Schematron as system id, so
     *         that the relative references it keeps are resolved against the Schematron
     *
     * @throws IllegalStateException if the Schematron resource cannot be resolved or if compilation fails for any
     *             reason, also if it references something outside of the repository, or if this compiler cannot confine
     *             its references
     */
    default Source compileToXslt(final URI schematronUri, final Function<URI, Source> rawResolver,
            final @Nullable ResourceResolver repositoryResolver) {
        if (repositoryResolver != null) {
            throw new IllegalStateException(
                    "The Schematron compiler '" + getId() + "' cannot confine the files a Schematron references to the repository");
        }
        return compileToXslt(schematronUri, rawResolver);
    }
}
