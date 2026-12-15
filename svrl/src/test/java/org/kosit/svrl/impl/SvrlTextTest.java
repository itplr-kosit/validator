package org.kosit.svrl.impl;

import static org.assertj.core.api.Assertions.assertThat;

import org.junit.jupiter.api.Test;
import org.oclc.purl.dsdl.svrl.FailedAssert;
import org.oclc.purl.dsdl.svrl.SchematronOutputType;

/**
 * Tests that the text of an SVRL message is read as plain text, whatever markup it contains (validator#242).
 */
class SvrlTextTest {

    private static final String SVRL_NS = "http://purl.oclc.org/dsdl/svrl";

    static SchematronOutputType svrlWithMessage(final String textContent) {
        final String xml = "<svrl:schematron-output xmlns:svrl=\"" + SVRL_NS + "\">"
                + "<svrl:failed-assert id=\"x\" test=\"false()\" location=\"/foo\"><svrl:text>" + textContent
                + "</svrl:text></svrl:failed-assert></svrl:schematron-output>";
        return new SvrlConverter().readXml(xml);
    }

    private static String plainTextOf(final String textContent) {
        final FailedAssert failedAssert = (FailedAssert) svrlWithMessage(textContent).getActivePatternOrActiveGroupAndFiredRule().get(0);
        return SvrlText.plainText(failedAssert.getText());
    }

    @Test
    void emphAndSpanContributeTheirTextAndKeepTheBlanksAround() {
        assertThat(plainTextOf("The <svrl:emph>root</svrl:emph> is <svrl:span class=\"x\">bad</svrl:span> end"))
                .isEqualTo("The root is bad end");
    }

    @Test
    void dirContributesItsText() {
        assertThat(plainTextOf("Text <svrl:dir dir=\"rtl\">reversed</svrl:dir> here")).isEqualTo("Text reversed here");
    }

    @Test
    void foreignMarkupContributesItsText() {
        assertThat(plainTextOf("A <b xmlns=\"urn:other\">bold <i>nested</i></b> word")).isEqualTo("A bold nested word");
    }

    @Test
    void onlyTheWholeTextIsTrimmed() {
        assertThat(plainTextOf("\n    First line\n    second line  ")).isEqualTo("First line\n    second line");
    }

    @Test
    void theMessagesOfAnOutputAreOnePerAssertion() {
        assertThat(svrlWithMessage("The <svrl:emph>root</svrl:emph> is bad").getMessages()).containsExactly("The root is bad");
    }
}
