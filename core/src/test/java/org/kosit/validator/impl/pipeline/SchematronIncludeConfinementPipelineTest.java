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
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.base.uri.UriHelper;
import org.kosit.conformatron.action.PrepareRulesAction;
import org.kosit.conformatron.pipeline.ConformanceValidationResult;
import org.kosit.validator.TestHelper;
import org.kosit.validator.impl.ConformanceValidation;
import org.kosit.validator.testdata.CountingHttpServer;

/**
 * #238 through the whole pipeline, the way the CLI runs a Schematron ({@code -r repo -S repo/<artifact>}): an
 * <code>sch:include</code> that leaves the repository stops the validation at prepare-rules, without a request to
 * anything outside of it.
 *
 * @author Andreas Schmitz
 */
public class SchematronIncludeConfinementPipelineTest {

    private static final String SCH = "http://purl.oclc.org/dsdl/schematron";

    /** The folder with the reproduction files, called {@code /path/to/files} in the issue. */
    @TempDir
    private Path files;

    private Path repo;

    private CountingHttpServer http;

    @BeforeEach
    public void setup() throws IOException {
        this.repo = Files.createDirectories(this.files.resolve("repo"));
        this.http = CountingHttpServer.start(pattern("OUTSIDE-HTTPSCH"));
        write("in.xml", "<foo/>");
        write("outinc.sch", pattern("OUTSIDE-RULE"));
        write("repo/lib/inc.sch", pattern("INSIDE-RULE"));
        write("repo/inc-out.sch", schema("<include href=\"../outinc.sch\"/>"));
        write("repo/inc-abs.sch", schema("<include href=\"" + this.files.toUri() + "outinc.sch\"/>"));
        write("repo/http-inc.sch", schema("<include href=\"" + this.http.uri("remote.sch") + "\"/>"));
        // the default compiler for a .sch is SchXslt 1, whose transpiler stylesheets for XSLT 2 lie in
        // classpath:/xslt/2.0/
        write("repo/inc-base-http.sch",
                schema("<include xml:base=\"classpath:/xslt/2.0/\" href=\"" + this.http.uri("remote.sch") + "\"/>"));
        write("repo/inc-in.sch", schema("<include href=\"lib/inc.sch\"/>"));
    }

    @AfterEach
    public void tearDown() {
        this.http.close();
    }

    private static String schema(final String content) {
        return "<schema xmlns=\"" + SCH + "\" queryBinding=\"xslt2\">" + content + "</schema>";
    }

    private static String pattern(final String message) {
        return "<pattern xmlns=\"" + SCH + "\"><rule context=\"/*\"><assert test=\"false()\">" + message + "</assert></rule></pattern>";
    }

    private void write(final String path, final String content) throws IOException {
        final Path file = this.files.resolve(path);
        Files.createDirectories(file.getParent());
        Files.writeString(file, content, StandardCharsets.UTF_8);
    }

    private ConformanceValidationResult run(final String artifact) {
        final URI repository = this.repo.toUri();
        return ConformanceValidation
                .adHoc(TestHelper.getTestProcessor(), List.of(UriHelper.resolve(repository, artifact, true)), repository, false)
                .validate(TestHelper.read(this.files.resolve("in.xml").toUri()));
    }

    private static String detectionTexts(final ConformanceValidationResult result) {
        return String.join("\n", result.getAllDetections().stream().map(d -> d.getAsString(Locale.ROOT)).toList());
    }

    @Test
    public void testSchIncludesOutsideTheRepositoryStopAtPrepareRules() {
        for (final String artifact : new String[] { "inc-out.sch", "inc-abs.sch", "http-inc.sch", "inc-base-http.sch" }) {
            final ConformanceValidationResult result = run(artifact);

            assertThat(result.getCancelledAt()).as(artifact).isEqualTo(CTActionType.PREPARE_RULES);
            assertThat(result.getAllDetections()).as(artifact).extracting(CTDetection::getCode)
                    .contains(PrepareRulesAction.CODE_RULE_PREPARE_ERROR);
            assertThat(detectionTexts(result)).as(artifact).contains("is not within the repository").doesNotContain("OUTSIDE");
        }
        assertThat(this.http.getRequestCount()).isZero();
    }

    @Test
    public void testSchIncludesInsideTheRepositoryStillWork() {
        final ConformanceValidationResult result = run("inc-in.sch");

        assertThat(result.isCompleted()).as(detectionTexts(result)).isTrue();
        assertThat(detectionTexts(result)).contains("INSIDE-RULE");
    }
}
