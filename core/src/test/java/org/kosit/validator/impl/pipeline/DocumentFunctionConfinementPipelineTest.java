package org.kosit.validator.impl.pipeline;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.IOException;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Locale;
import java.util.UUID;
import java.util.jar.JarOutputStream;
import java.util.zip.ZipEntry;

import org.conformatron.api.model.action.CTActionType;
import org.conformatron.api.model.detection.CTDetection;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.base.uri.UriHelper;
import org.kosit.conformatron.action.ApplyRulesAction;
import org.kosit.conformatron.pipeline.ConformanceValidationResult;
import org.kosit.validator.TestHelper;
import org.kosit.validator.impl.ConformanceValidation;
import org.kosit.validator.testdata.CountingHttpServer;

/**
 * #235: while a rule set of a repository with the default resolving mode STRICT_RELATIVE runs, <code>document()</code>
 * can not read anything outside of that repository. The reproduction files of the issue are written to a temporary
 * folder and run the way the CLI runs them ({@code -r repo -S repo/<artifact>}), through the whole pipeline. The other
 * resolving modes are tested on the repository in the schematron module.
 *
 * @author Andreas Schmitz
 */
public class DocumentFunctionConfinementPipelineTest {

    /** The folder with the reproduction files, called {@code /path/to/files} in the issue. */
    @TempDir
    private Path files;

    private Path repo;

    private CountingHttpServer http;

    @BeforeEach
    public void setup() throws IOException {
        this.repo = Files.createDirectories(this.files.resolve("repo"));
        this.http = CountingHttpServer.start("<s>OUTSIDE-HTTPXML</s>");
        write("in.xml", "<foo/>");
        write("secret.xml", "<s>TOPSECRET-XML</s>");
        write("secret.txt", "TOPSECRET-TXT");
        write("repo/data/inside.xml", "<s>INSIDE-XML</s>");
        Files.createDirectories(this.repo.resolve("sub"));
        write("repo/doc-rel.xsl", leak("document('../secret.xml')"));
        write("repo/doc-abs.xsl", leak("document('" + absolute("secret.xml") + "')"));
        write("repo/doc-dots.xsl", leak("document('" + absolute("repo/../secret.xml") + "')"));
        write("repo/doc-pct.xsl", leak("document('" + absolute("repo/%2e%2e/secret.xml") + "')"));
        write("repo/http.xsl", leak("document('" + this.http.uri("remote.xml") + "')"));
        write("repo/text-rel.xsl", leak("unparsed-text('../secret.txt')"));
        write("repo/text-dots.xsl", leak("unparsed-text('" + absolute("repo/../secret.txt") + "')"));
        write("repo/doc-in.xsl", leak("document('data/inside.xml')"));
        write("repo/doc-in-abs.xsl", leak("document('" + absolute("repo/sub/../data/inside.xml") + "')"));
    }

    @AfterEach
    public void tearDown() {
        this.http.close();
    }

    private void write(final String path, final String content) throws IOException {
        final Path file = this.files.resolve(path);
        Files.createDirectories(file.getParent());
        Files.writeString(file, content, StandardCharsets.UTF_8);
    }

    private String absolute(final String path) {
        return this.files.toUri() + path;
    }

    private static String leak(final String expression) {
        return "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\" xmlns:svrl=\"http://purl.oclc.org/dsdl/svrl\""
                + " version=\"2.0\"><xsl:template match=\"/\"><svrl:schematron-output><svrl:fired-rule context=\"/\"/>"
                + "<svrl:failed-assert test=\"x\" location=\"/\"><svrl:text>LEAK:<xsl:value-of select=\"" + expression + "\"/>"
                + "</svrl:text></svrl:failed-assert></svrl:schematron-output></xsl:template></xsl:stylesheet>";
    }

    private ConformanceValidationResult run(final URI repository, final String artifact, final boolean resolveInArchive) {
        return ConformanceValidation
                .adHoc(TestHelper.getTestProcessor(), List.of(UriHelper.resolve(repository, artifact, true)), repository, resolveInArchive)
                .validate(TestHelper.read(this.files.resolve("in.xml").toUri()));
    }

    private static String texts(final ConformanceValidationResult result) {
        return String.join("\n", result.getAllDetections().stream().map(d -> d.getAsString(Locale.ROOT)).toList());
    }

    private static List<String> codes(final ConformanceValidationResult result) {
        return result.getAllDetections().stream().map(CTDetection::getCode).toList();
    }

    @Test
    public void testDocumentOutsideTheRepositoryIsRejected() {
        // a repository outside of an archive is confined the same way, whether reaching into archives is allowed or not
        for (final boolean resolveInArchive : new boolean[] { false, true }) {
            assertOutsideIsRejected(resolveInArchive);
        }
        assertThat(this.http.getRequestCount()).isZero();
    }

    private void assertOutsideIsRejected(final boolean resolveInArchive) {
        for (final String artifact : new String[] { "doc-rel.xsl", "doc-abs.xsl", "doc-dots.xsl", "doc-pct.xsl", "http.xsl", "text-rel.xsl",
                "text-dots.xsl" }) {
            final ConformanceValidationResult result = run(this.repo.toUri(), artifact, resolveInArchive);

            assertThat(result.getCancelledAt()).as(artifact).isEqualTo(CTActionType.APPLY_RULES);
            assertThat(codes(result)).as(artifact).contains(ApplyRulesAction.CODE_RULE_ENGINE_ERROR);
            assertThat(texts(result)).as(artifact).doesNotContain("LEAK:").doesNotContain("TOPSECRET").doesNotContain("OUTSIDE-HTTPXML");
        }
    }

    @Test
    public void testDocumentInsideTheRepositoryStillWorks() {
        for (final boolean resolveInArchive : new boolean[] { false, true }) {
            for (final String artifact : new String[] { "doc-in.xsl", "doc-in-abs.xsl" }) {
                final ConformanceValidationResult result = run(this.repo.toUri(), artifact, resolveInArchive);

                assertThat(result.isCompleted()).as(artifact).isTrue();
                assertThat(texts(result)).as(artifact).contains("LEAK:INSIDE-XML");
            }
        }
    }

    @Test
    public void testDocumentInsideAJarRepository() throws IOException {
        // the JDK keeps a jar opened through a jar: URL open, and Windows does not delete an open file, so the jar
        // lives in the build folder instead of the temporary folder
        final Path jar = Files.createDirectories(Path.of("target", "document-confinement", UUID.randomUUID().toString()))
                .resolve("rules.jar").toAbsolutePath();
        // File#toURI gives file:/C:/..., the form URI#resolve produces, which Scenario#adHoc compares the artifacts
        // with
        final URI base = URI.create("jar:" + jar.toFile().toURI() + "!/repo/");
        try ( final JarOutputStream out = new JarOutputStream(Files.newOutputStream(jar)) ) {
            entry(out, "secret.xml", "<s>TOPSECRET-XML</s>");
            entry(out, "repo/data/inside.xml", "<s>INSIDE-XML</s>");
            entry(out, "repo/doc-in.xsl", leak("document('data/inside.xml')"));
            entry(out, "repo/doc-rel.xsl", leak("document('../secret.xml')"));
            entry(out, "repo/doc-dots.xsl", leak("document('" + base + "../secret.xml')"));
        }

        assertThat(texts(run(base, "doc-in.xsl", true))).contains("LEAK:INSIDE-XML");
        for (final String artifact : new String[] { "doc-rel.xsl", "doc-dots.xsl" }) {
            final ConformanceValidationResult result = run(base, artifact, true);
            assertThat(result.getCancelledAt()).as(artifact).isEqualTo(CTActionType.APPLY_RULES);
            assertThat(texts(result)).as(artifact).doesNotContain("TOPSECRET");
        }
    }

    private static void entry(final JarOutputStream out, final String name, final String content) throws IOException {
        out.putNextEntry(new ZipEntry(name));
        out.write(content.getBytes(StandardCharsets.UTF_8));
        out.closeEntry();
    }
}
