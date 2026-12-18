package org.kosit.schematron.compiler;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.net.URI;
import java.util.function.Function;

import javax.xml.transform.Source;
import javax.xml.transform.stream.StreamSource;

import org.junit.jupiter.api.Test;
import org.kosit.schematron.resolve.RelativeUriResolver;

/**
 * Tests the default of {@link SchematronCompiler#compileToXslt(URI, Function, net.sf.saxon.lib.ResourceResolver)} for a
 * compiler that only knows the method without repository resolver.
 *
 * @author Andreas Schmitz
 */
public class SchematronCompilerTest {

    private static final Source COMPILED = new StreamSource("compiled.xsl");

    /** A compiler written before the repository resolver existed. */
    private final SchematronCompiler compiler = new SchematronCompiler() {

        @Override
        public String getId() {
            return "legacy";
        }

        @Override
        public Source compileToXslt(final URI schematronUri, final Function<URI, Source> rawResolver) {
            return COMPILED;
        }
    };

    @Test
    public void testWithoutRepositoryResolverTheCompilerIsUsedAsBefore() {
        assertThat(this.compiler.compileToXslt(URI.create("a.sch"), _ -> null, null)).isSameAs(COMPILED);
    }

    @Test
    public void testACompilerThatCanNotConfineIsRejectedWithARepositoryResolver() {
        // failing is safer than compiling a Schematron whose includes may leave the repository
        assertThatThrownBy(
                () -> this.compiler.compileToXslt(URI.create("a.sch"), _ -> null, new RelativeUriResolver(URI.create("file:/repo/"))))
                        .isInstanceOf(IllegalStateException.class).hasMessageContaining("legacy");
    }
}
