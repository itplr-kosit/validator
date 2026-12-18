package org.kosit.schematron.resolve;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.kosit.schematron.resolve.ReproductionFiles.SCH;
import static org.kosit.schematron.resolve.ReproductionFiles.XSL;
import static org.kosit.schematron.resolve.ReproductionFiles.repository;
import static org.kosit.schematron.resolve.ReproductionFiles.variable;

import java.io.IOException;
import java.net.URI;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Map;
import java.util.UUID;

import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;
import org.kosit.schematron.ContentRepository;
import org.kosit.schematron.compiler.IsoSchematronCompiler;
import org.kosit.schematron.compiler.SchXslt2Compiler;
import org.kosit.schematron.compiler.SchXsltCompiler;
import org.kosit.validator.testdata.CountingHttpServer;

/**
 * #238: <code>sch:include</code> and <code>sch:extends</code> of a Schematron in a repository with the default
 * resolving mode {@link ResolvingMode#STRICT_RELATIVE} can not load anything outside of the repository, with each of
 * the three compilers. The HTTP cases point to a local server that counts the requests it gets.
 *
 * @author Andreas Schmitz
 */
public class SchematronIncludeConfinementTest {

    /** The query binding each compiler is used with: SchXslt2 only knows XSLT 3. */
    private static final Map<String, String> QUERY_BINDING_OF = Map.of(SchXsltCompiler.COMPILER_ID, "xslt2", SchXslt2Compiler.COMPILER_ID,
            "xslt3", IsoSchematronCompiler.COMPILER_ID, "xslt2");

    /** The classpath folder of the transpiler stylesheets of each compiler, for that query binding. */
    private static final Map<String, String> TRANSPILER_LOCATION_OF = Map.of(SchXsltCompiler.COMPILER_ID, "classpath:/xslt/2.0/",
            SchXslt2Compiler.COMPILER_ID, "classpath:/content/", IsoSchematronCompiler.COMPILER_ID,
            "classpath:/schematron/iso-schematron-xslt2/");

    @TempDir
    private Path folder;

    private ReproductionFiles files;

    private CountingHttpServer http;

    @BeforeEach
    public void setup() throws IOException {
        this.files = new ReproductionFiles(this.folder);
        this.http = CountingHttpServer.start(pattern("OUTSIDE-HTTPSCH"));
    }

    @AfterEach
    public void tearDown() {
        this.http.close();
    }

    private static String pattern(final String message) {
        return "<pattern xmlns=\"" + SCH + "\"><rule context=\"/*\"><assert test=\"false()\">" + message + "</assert></rule></pattern>";
    }

    private static String rule(final String message) {
        return "<rule xmlns=\"" + SCH + "\"><assert test=\"false()\">" + message + "</assert></rule>";
    }

    private void writeReproduction(final String compilerId) throws IOException {
        final String schema = "<schema xmlns=\"" + SCH + "\" queryBinding=\"" + QUERY_BINDING_OF.get(compilerId) + "\">";
        this.files.write("outinc.sch", pattern("OUTSIDE-RULE"));
        this.files.write("outrule.sch", rule("OUTSIDE-EXTENDS"));
        this.files.write("repo/inc-out.sch", schema + "<include href=\"../outinc.sch\"/></schema>");
        this.files.write("repo/inc-abs.sch", schema + "<include href=\"" + this.files.absolute("outinc.sch") + "\"/></schema>");
        this.files.write("repo/inc-dots.sch", schema + "<include href=\"" + this.files.absolute("repo/../outinc.sch") + "\"/></schema>");
        this.files.write("repo/http-inc.sch", schema + "<include href=\"" + this.http.uri("remote.sch") + "\"/></schema>");
        this.files.write("repo/ext-out.sch",
                schema + "<pattern><rule context=\"/*\"><extends href=\"../outrule.sch\"/></rule></pattern></schema>");
        this.files.write("repo/ext-http.sch",
                schema + "<pattern><rule context=\"/*\"><extends href=\"" + this.http.uri("remote.sch") + "\"/></rule></pattern></schema>");
        // xml:base makes the transpiler stylesheets the base of the request, which must not lift the confinement
        final String transpiler = TRANSPILER_LOCATION_OF.get(compilerId);
        this.files.write("repo/inc-base-http.sch",
                schema + "<include xml:base=\"" + transpiler + "\" href=\"" + this.http.uri("remote.sch") + "\"/></schema>");
        this.files.write("repo/inc-base-file.sch",
                schema + "<include xml:base=\"" + transpiler + "\" href=\"" + this.files.absolute("outinc.sch") + "\"/></schema>");
        this.files.write("repo/ext-base-http.sch", schema + "<pattern><rule context=\"/*\"><extends xml:base=\"" + transpiler + "\" href=\""
                + this.http.uri("remote.sch") + "\"/></rule></pattern></schema>");
        // within the repository
        this.files.write("repo/lib/inc.sch", pattern("INSIDE-RULE"));
        this.files.write("repo/lib/rule.sch", rule("INSIDE-EXTENDS"));
        this.files.write("repo/inc-in.sch", schema + "<include href=\"lib/inc.sch\"/></schema>");
        this.files.write("repo/lib/patterns.sch",
                "<schema xmlns=\"" + SCH + "\">" + pattern("INSIDE-FRAGMENT").replace("<pattern ", "<pattern id=\"p\" ") + "</schema>");
        this.files.write("repo/inc-fragment.sch", schema + "<include href=\"lib/patterns.sch#p\"/></schema>");
        this.files.write("repo/ext-in.sch",
                schema + "<pattern><rule context=\"/*\"><extends href=\"lib/rule.sch\"/></rule></pattern></schema>");
    }

    @ParameterizedTest
    @ValueSource(strings = { SchXsltCompiler.COMPILER_ID, SchXslt2Compiler.COMPILER_ID, IsoSchematronCompiler.COMPILER_ID })
    public void testSchIncludesAndExtendsOutsideTheRepositoryAreRejected(final String compilerId) throws IOException {
        writeReproduction(compilerId);
        final ContentRepository repository = this.files.strictRelative();

        for (final String artifact : new String[] { "inc-out.sch", "inc-abs.sch", "inc-dots.sch", "http-inc.sch", "ext-out.sch",
                "ext-http.sch", "inc-base-http.sch", "inc-base-file.sch", "ext-base-http.sch" }) {
            assertThatThrownBy(() -> repository.loadSchematronXslt(compilerId, URI.create(artifact))).as(artifact)
                    .isInstanceOf(IllegalStateException.class)
                    // SchXslt 1 asks doc-available() first, so Saxon reports the rejected document as not available
                    .satisfiesAnyOf(e -> assertThat(e).hasStackTraceContaining("not within the repository"),
                            e -> assertThat(e).hasStackTraceContaining("marked not available"));
        }
        assertThat(this.http.getRequestCount()).isZero();
    }

    @ParameterizedTest
    @ValueSource(strings = { SchXsltCompiler.COMPILER_ID, SchXslt2Compiler.COMPILER_ID, IsoSchematronCompiler.COMPILER_ID })
    public void testAnOpaqueXmlBaseDoesNotLeadOutOfTheRepository(final String compilerId) throws IOException {
        // the opaque form classpath:xslt/2.0/ of a transpiler location, with a relative href: what is checked has to be
        // what is opened, otherwise the href is resolved against the working directory of the JVM
        final String transpiler = TRANSPILER_LOCATION_OF.get(compilerId).replace("classpath:/", "classpath:");
        final Path secret = Files.createDirectories(Path.of("target", "xml-base", UUID.randomUUID().toString())).resolve("secret.sch");
        Files.writeString(secret, pattern("OUTSIDE-WORKDIR"));
        final String href = Path.of("").toAbsolutePath().relativize(secret.toAbsolutePath()).toString().replace('\\', '/');
        final String schema = "<schema xmlns=\"" + SCH + "\" queryBinding=\"" + QUERY_BINDING_OF.get(compilerId) + "\">";
        this.files.write("repo/inc-base-opaque.sch", schema + "<include xml:base=\"" + transpiler + "\" href=\"" + href + "\"/></schema>");
        final ContentRepository repository = this.files.strictRelative();

        assertThatThrownBy(() -> repository.loadSchematronXslt(compilerId, URI.create("inc-base-opaque.sch")))
                .isInstanceOf(IllegalStateException.class);
    }

    @ParameterizedTest
    @ValueSource(strings = { SchXsltCompiler.COMPILER_ID, SchXslt2Compiler.COMPILER_ID, IsoSchematronCompiler.COMPILER_ID })
    public void testSchIncludesAndExtendsInsideTheRepositoryStillWork(final String compilerId) throws Exception {
        writeReproduction(compilerId);
        final ContentRepository repository = this.files.strictRelative();

        assertThat(this.files.run(repository.loadSchematronXslt(compilerId, URI.create("inc-in.sch")))).contains("INSIDE-RULE");
        assertThat(this.files.run(repository.loadSchematronXslt(compilerId, URI.create("ext-in.sch")))).contains("INSIDE-EXTENDS");
        assertThat(this.files.run(repository.loadSchematronXslt(compilerId, URI.create("inc-fragment.sch")))).contains("INSIDE-FRAGMENT");
    }

    @ParameterizedTest
    @ValueSource(strings = { SchXsltCompiler.COMPILER_ID, SchXslt2Compiler.COMPILER_ID, IsoSchematronCompiler.COMPILER_ID })
    public void testSchIncludesAreNotConfinedWithStrictLocal(final String compilerId) throws Exception {
        writeReproduction(compilerId);
        final ContentRepository repository = repository(new StrictLocalResolvingStrategy(), this.files.repo().toUri());

        // only the default mode STRICT_RELATIVE confines the rule sets, the other modes stay as they are
        assertThat(this.files.run(repository.loadSchematronXslt(compilerId, URI.create("inc-out.sch")))).contains("OUTSIDE-RULE");
    }

    @ParameterizedTest
    @ValueSource(strings = { SchXsltCompiler.COMPILER_ID, SchXslt2Compiler.COMPILER_ID, IsoSchematronCompiler.COMPILER_ID })
    public void testAnXslIncludeKeptByTheTranspilationIsResolvedAgainstTheSchematron(final String compilerId) throws Exception {
        this.files.write("outside.xsl", variable("OUTSIDE-IMPORT"));
        this.files.write("repo/lib/inner.xsl", variable("INSIDE-IMPORT"));
        final String head = "<schema xmlns=\"" + SCH + "\" xmlns:xsl=\"" + XSL + "\" queryBinding=\"" + QUERY_BINDING_OF.get(compilerId)
                + "\">";
        final String tail = "<pattern><rule context=\"/*\"><report test=\"true()\"><value-of select=\"$v\"/></report></rule></pattern></schema>";
        this.files.write("repo/xsl-in.sch", head + "<xsl:include href=\"lib/inner.xsl\"/>" + tail);
        this.files.write("repo/xsl-out.sch", head + "<xsl:include href=\"../outside.xsl\"/>" + tail);
        final ContentRepository repository = this.files.strictRelative();

        assertThat(this.files.run(repository.loadSchematronXslt(compilerId, URI.create("xsl-in.sch")))).contains("INSIDE-IMPORT");
        assertThatThrownBy(() -> repository.loadSchematronXslt(compilerId, URI.create("xsl-out.sch")))
                .isInstanceOf(IllegalStateException.class).hasStackTraceContaining("not within the repository");
    }
}
