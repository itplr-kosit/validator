package org.kosit.schematron.util;

import static org.assertj.core.api.Assertions.assertThat;

import java.util.Locale;

import org.conformatron.api.model.detection.CTDetectionList;
import org.conformatron.api.model.detection.CTStandardSeverity;
import org.junit.jupiter.api.Test;
import org.oclc.purl.dsdl.svrl.FailedAssert;
import org.kosit.svrl.impl.SvrlConverter;
import org.oclc.purl.dsdl.svrl.SchematronOutputType;

/**
 * Tests the SVRL severity mapping of {@link SvrlDetections}: {@code @role} takes precedence, {@code @flag} is the
 * fallback (XRechnung rules carry the level in {@code @flag} — regression from the XRechnung E2E run).
 */
public class SvrlDetectionsTest {

    private static SchematronOutputType svrlWith(final String id, final String role, final String flag) {
        final FailedAssert failedAssert = new FailedAssert();
        failedAssert.setId(id);
        failedAssert.setRole(role);
        failedAssert.getFlag().add(flag);
        final SchematronOutputType svrl = new SchematronOutputType();
        svrl.getActivePatternOrActiveGroupAndFiredRule().add(failedAssert);
        return svrl;
    }

    private static CTStandardSeverity severityOf(final SchematronOutputType svrl) {
        final CTDetectionList detections = SvrlDetections.toDetections(svrl, "test.xml");
        return (CTStandardSeverity) detections.getAll().get(0).getSeverity();
    }

    @Test
    public void testFlagIsTheFallbackForMissingRole() {
        assertThat(severityOf(svrlWith("BR-DE-TMP-32", null, "information"))).isEqualTo(CTStandardSeverity.NONE);
        assertThat(severityOf(svrlWith("X", null, "warning"))).isEqualTo(CTStandardSeverity.WARNING);
        assertThat(severityOf(svrlWith("X", null, "fatal"))).isEqualTo(CTStandardSeverity.ERROR);
    }

    @Test
    public void testRoleTakesPrecedenceOverFlag() {
        assertThat(severityOf(svrlWith("X", "warning", "fatal"))).isEqualTo(CTStandardSeverity.WARNING);
    }

    @Test
    public void testUnclassifiedAssertDefaultsToError() {
        assertThat(severityOf(svrlWith("X", null, null))).isEqualTo(CTStandardSeverity.ERROR);
    }

    @Test
    public void testMarkupInAMessageIsReadAsText() {
        // emph, span and dir used to be printed with Object.toString and the blanks between them lost
        final SchematronOutputType svrl = new SvrlConverter()
                .readXml("<svrl:schematron-output xmlns:svrl=\"http://purl.oclc.org/dsdl/svrl\">"
                        + "<svrl:failed-assert id=\"x\" test=\"false()\" location=\"/foo\"><svrl:text>The <svrl:emph>root</svrl:emph> is "
                        + "<svrl:span class=\"x\">bad</svrl:span> <svrl:dir dir=\"ltr\">really</svrl:dir> end</svrl:text></svrl:failed-assert>"
                        + "</svrl:schematron-output>");
        final CTDetectionList detections = SvrlDetections.toDetections(svrl, "test.xml");
        assertThat(detections.getAll().get(0).getText().getDisplayTextOrFallback(Locale.ROOT)).isEqualTo("The root is bad really end");
    }
}
