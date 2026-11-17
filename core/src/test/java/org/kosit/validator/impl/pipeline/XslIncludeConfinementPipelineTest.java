package org.kosit.validator.impl.pipeline;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.IOException;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Locale;

import org.conformatron.api.model.action.CTActionType;
import org.conformatron.api.model.detection.CTDetection;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.base.uri.UriHelper;
import org.kosit.conformatron.action.PrepareRulesAction;
import org.kosit.conformatron.pipeline.ConformanceValidationResult;
import org.kosit.validator.TestHelper;
import org.kosit.validator.impl.ConformanceValidation;

/**
 * #237 through the whole pipeline, the way the CLI runs a rule set ({@code -r repo -S repo/<artifact>}): an
 * <code>xsl:include</code> or <code>xsl:import</code> with an absolute URI that leaves the repository stops the
 * validation at prepare-rules.
 *
 * @author Andreas Schmitz
 */
public class XslIncludeConfinementPipelineTest {

    /** The folder with the reproduction files, called {@code /path/to/files} in the issue. */
    @TempDir
    private Path files;

    private Path repo;

    @BeforeEach
    public void setup() throws IOException {
        this.repo = Files.createDirectories(this.files.resolve("repo"));
        write("in.xml", "<foo/>");
        write("outside.xsl", variable("OUTSIDE-IMPORT"));
        write("repo/lib/inner.xsl", variable("INSIDE-IMPORT"));
        write("repo/include-rel.xsl", xslWith("<xsl:include href=\"../outside.xsl\"/>"));
        write("repo/include-dots.xsl", xslWith("<xsl:include href=\"" + absolute("repo/../outside.xsl") + "\"/>"));
        write("repo/import-dots.xsl", xslWith("<xsl:import href=\"" + absolute("repo/../outside.xsl") + "\"/>"));
        write("repo/include-pct.xsl", xslWith("<xsl:include href=\"" + absolute("repo/%2e%2e/outside.xsl") + "\"/>"));
        write("repo/include-in.xsl", xslWith("<xsl:include href=\"" + absolute("repo/lib/../lib/inner.xsl") + "\"/>"));
    }

    private void write(final String path, final String content) throws IOException {
        final Path file = this.files.resolve(path);
        Files.createDirectories(file.getParent());
        Files.writeString(file, content, StandardCharsets.UTF_8);
    }

    private String absolute(final String path) {
        return this.files.toUri() + path;
    }

    private static String xslWith(final String declaration) {
        return "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\" xmlns:svrl=\"http://purl.oclc.org/dsdl/svrl\""
                + " version=\"2.0\">" + declaration + "<xsl:template match=\"/\"><svrl:schematron-output><svrl:fired-rule context=\"/\"/>"
                + "<svrl:failed-assert test=\"x\" location=\"/\"><svrl:text>LEAK:<xsl:value-of select=\"$v\"/></svrl:text>"
                + "</svrl:failed-assert></svrl:schematron-output></xsl:template></xsl:stylesheet>";
    }

    private static String variable(final String value) {
        return "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\" version=\"2.0\"><xsl:variable name=\"v\" select=\"'"
                + value + "'\"/></xsl:stylesheet>";
    }

    private ConformanceValidationResult run(final String artifact) {
        final URI repository = this.repo.toUri();
        return ConformanceValidation
                .adHoc(TestHelper.getTestProcessor(), List.of(UriHelper.resolve(repository, artifact, true)), repository, false)
                .validate(TestHelper.read(this.files.resolve("in.xml").toUri()));
    }

    private static String texts(final ConformanceValidationResult result) {
        return String.join("\n", result.getAllDetections().stream().map(d -> d.getAsString(Locale.ROOT)).toList());
    }

    @Test
    public void testXslIncludesAndImportsOutsideTheRepositoryStopAtPrepareRules() {
        for (final String artifact : new String[] { "include-rel.xsl", "include-dots.xsl", "import-dots.xsl", "include-pct.xsl" }) {
            final ConformanceValidationResult result = run(artifact);

            assertThat(result.getCancelledAt()).as(artifact).isEqualTo(CTActionType.PREPARE_RULES);
            assertThat(result.getAllDetections()).as(artifact).extracting(CTDetection::getCode)
                    .contains(PrepareRulesAction.CODE_RULE_PREPARE_ERROR);
            assertThat(texts(result)).as(artifact).doesNotContain("OUTSIDE-IMPORT");
        }
    }

    @Test
    public void testXslIncludesInsideTheRepositoryStillWork() {
        final ConformanceValidationResult result = run("include-in.xsl");

        assertThat(result.isCompleted()).isTrue();
        assertThat(texts(result)).contains("LEAK:INSIDE-IMPORT");
    }
}
