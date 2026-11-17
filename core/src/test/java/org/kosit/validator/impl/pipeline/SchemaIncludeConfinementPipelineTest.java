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
 * through the whole pipeline, the way the CLI runs a schema ({@code -r repo -S repo/<artifact>}): an
 * <code>xs:include</code> that leaves the repository stops the validation at prepare-rules.
 *
 * @author Andreas Schmitz
 */
public class SchemaIncludeConfinementPipelineTest {

    /** The folder with the reproduction files, called {@code /path/to/files} in the issue. */
    @TempDir
    private Path files;

    private Path repo;

    @BeforeEach
    public void setup() throws IOException {
        this.repo = Files.createDirectories(this.files.resolve("repo"));
        write("in.xml", "<foo/>");
        write("outside.xsd", xsd("<xs:element name=\"foo\"/>"));
        write("repo/lib/inner.xsd", xsd("<xs:element name=\"foo\"/>"));
        write("repo/inc-rel.xsd", xsd("<xs:include schemaLocation=\"../outside.xsd\"/>"));
        write("repo/inc-dots.xsd", xsd("<xs:include schemaLocation=\"" + this.files.toUri() + "repo/%2e%2e/outside.xsd\"/>"));
        write("repo/inc-abs.xsd", xsd("<xs:include schemaLocation=\"" + this.files.toUri() + "outside.xsd\"/>"));
        write("outside-ns.xsd", xsd(" targetNamespace=\"urn:o\"", "<xs:element name=\"o\"/>"));
        write("repo/import-out.xsd", xsd("<xs:import namespace=\"urn:o\" schemaLocation=\"../outside-ns.xsd\"/>"));
        write("repo/inc-in.xsd", xsd("<xs:include schemaLocation=\"lib/inner.xsd\"/>"));
    }

    private static String xsd(final String content) {
        return xsd("", content);
    }

    private static String xsd(final String attributes, final String content) {
        return "<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\"" + attributes + ">" + content + "</xs:schema>";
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
    public void testSchemaIncludesOutsideTheRepositoryStopAtPrepareRules() {
        for (final String artifact : new String[] { "inc-rel.xsd", "inc-abs.xsd", "inc-dots.xsd", "import-out.xsd" }) {
            final ConformanceValidationResult result = run(artifact);

            assertThat(result.getCancelledAt()).as(artifact).isEqualTo(CTActionType.PREPARE_RULES);
            assertThat(result.getAllDetections()).as(artifact).extracting(CTDetection::getCode)
                    .contains(PrepareRulesAction.CODE_RULE_PREPARE_ERROR);
            assertThat(detectionTexts(result)).as(artifact).contains("is not within the repository");
        }
    }

    @Test
    public void testSchemaIncludesInsideTheRepositoryStillWork() {
        final ConformanceValidationResult result = run("inc-in.xsd");

        assertThat(result.isCompleted()).as(detectionTexts(result)).isTrue();
        assertThat(result.getAllDetections()).extracting(CTDetection::getCode).doesNotContain(PrepareRulesAction.CODE_RULE_PREPARE_ERROR);
    }
}
