package org.kosit.validator.impl.xml;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;

import org.assertj.core.api.SoftAssertions;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.schematron.compiler.IsoSchematronCompiler;
import org.kosit.schematron.compiler.SchXslt2Compiler;
import org.kosit.schematron.compiler.SchXsltCompiler;
import org.kosit.validator.impl.conformatron.action.ApplyRulesAction;
import org.kosit.validator.impl.conformatron.action.PrepareRulesAction;

/**
 * #236: a DOCTYPE in a rule file - a Schematron, a Schematron it includes, an XSLT - is rejected, so an external entity
 * can not bring the content of a local file into the report. This has to hold for the <b>first</b> rule file a JVM
 * loads: the protection used to be a side effect of an earlier parse with the hardened processor, so a test in a shared
 * JVM passes even without it. Every case therefore runs in a JVM of its own, see {@link RuleFileXxeProbe}.
 *
 * @author Andreas Schmitz
 */
public class RuleFileXxeTest {

    private static final String SCH = "http://purl.oclc.org/dsdl/schematron";

    /** The folder with the reproduction files, called {@code /path/to/files} in the issue. */
    @TempDir
    private Path files;

    private void write(final String path, final String content) throws IOException {
        final Path file = this.files.resolve(path);
        Files.createDirectories(file.getParent());
        Files.writeString(file, content, StandardCharsets.UTF_8);
    }

    private String doctype() {
        // the file lies in the repository, so that only the DOCTYPE stands in the way, not the confinement of the
        // repository
        return "<!DOCTYPE x [<!ENTITY s SYSTEM \"" + this.files.resolve("repo/secret.txt").toUri() + "\">]>";
    }

    @BeforeEach
    public void setup() throws IOException {
        write("in.xml", "<foo/>");
        write("repo/secret.txt", "TOPSECRET-TXT");
        for (final String queryBinding : new String[] { "xslt2", "xslt3" }) {
            final String schema = "<schema xmlns=\"" + SCH + "\" queryBinding=\"" + queryBinding + "\">";
            write("repo/" + queryBinding + "/xxe-inc.sch", schema + "<include href=\"inc.sch\"/></schema>");
            write("repo/" + queryBinding + "/inc.sch", "<?xml version=\"1.0\"?>" + doctype() + "<pattern xmlns=\"" + SCH
                    + "\"><rule context=\"/*\"><assert test=\"false()\">LEAK:&s;</assert></rule></pattern>");
            write("repo/" + queryBinding + "/xxe-main.sch", doctype() + schema
                    + "<pattern><rule context=\"/*\"><assert test=\"false()\">LEAK:&s;</assert></rule></pattern></schema>");
            // a Schematron whose generated XSLT keeps an xsl:include of a module with the DOCTYPE
            write("repo/" + queryBinding + "/xxe-xslinc.sch",
                    "<schema xmlns=\"" + SCH + "\" xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\"" + " queryBinding=\"" + queryBinding
                            + "\"><xsl:include href=\"../xxe-module.xsl\"/><pattern><rule context=\"/*\">"
                            + "<assert test=\"false()\"><value-of select=\"$v\"/></assert></rule></pattern></schema>");
            write("repo/" + queryBinding + "/plain.sch",
                    schema + "<pattern><rule context=\"/*\"><assert test=\"false()\">GOT:<value-of select=\"name()\"/></assert></rule>"
                            + "</pattern></schema>");
        }
        write("repo/xxe-text.xsl", doctype() + "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\""
                + " xmlns:svrl=\"http://purl.oclc.org/dsdl/svrl\" version=\"2.0\"><xsl:template match=\"/\"><svrl:schematron-output>"
                + "<svrl:fired-rule context=\"/\"/><svrl:failed-assert test=\"x\" location=\"/\"><svrl:text>LEAK:&s;</svrl:text>"
                + "</svrl:failed-assert></svrl:schematron-output></xsl:template></xsl:stylesheet>");
        // an XSLT that includes a module without DOCTYPE
        write("repo/plain-module.xsl", "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\" version=\"2.0\">"
                + "<xsl:variable name=\"v\">GOT:foo</xsl:variable></xsl:stylesheet>");
        write("repo/plain-include.xsl", "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\" version=\"2.0\">"
                + "<xsl:include href=\"plain-module.xsl\"/><xsl:template match=\"/\"><out><xsl:value-of select=\"$v\"/></out></xsl:template>"
                + "</xsl:stylesheet>");
        // an XSLT that includes a module with a DOCTYPE from the class path, outside of any repository
        write("repo/xxe-classpath.xsl", "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\""
                + " xmlns:svrl=\"http://purl.oclc.org/dsdl/svrl\" version=\"2.0\"><xsl:include href=\"classpath:/xxe/classpath-module.xsl\"/>"
                + "<xsl:template match=\"/\"><svrl:schematron-output><svrl:fired-rule context=\"/\"/><svrl:failed-assert test=\"x\""
                + " location=\"/\"><svrl:text><xsl:value-of select=\"$v\"/></svrl:text></svrl:failed-assert></svrl:schematron-output>"
                + "</xsl:template></xsl:stylesheet>");
        // an XSLT that reads a document with the DOCTYPE while it runs
        write("repo/doctype.xml", doctype() + "<x>LEAK:&s;</x>");
        write("repo/xxe-document.xsl", "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\""
                + " xmlns:svrl=\"http://purl.oclc.org/dsdl/svrl\" version=\"2.0\"><xsl:template match=\"/\"><svrl:schematron-output>"
                + "<svrl:fired-rule context=\"/\"/><svrl:failed-assert test=\"x\" location=\"/\"><svrl:text>"
                + "<xsl:value-of select=\"document('doctype.xml')\"/></svrl:text></svrl:failed-assert></svrl:schematron-output>"
                + "</xsl:template></xsl:stylesheet>");
        // an XSLT that includes a module with the DOCTYPE
        write("repo/xxe-module.xsl", doctype() + "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\" version=\"2.0\">"
                + "<xsl:variable name=\"v\">LEAK:&s;</xsl:variable></xsl:stylesheet>");
        write("repo/xxe-include.xsl", "<xsl:stylesheet xmlns:xsl=\"http://www.w3.org/1999/XSL/Transform\""
                + " xmlns:svrl=\"http://purl.oclc.org/dsdl/svrl\" version=\"2.0\"><xsl:include href=\"xxe-module.xsl\"/>"
                + "<xsl:template match=\"/\"><svrl:schematron-output><svrl:fired-rule context=\"/\"/><svrl:failed-assert test=\"x\""
                + " location=\"/\"><svrl:text><xsl:value-of select=\"$v\"/></svrl:text></svrl:failed-assert></svrl:schematron-output>"
                + "</xsl:template></xsl:stylesheet>");
    }

    /**
     * One run of {@link RuleFileXxeProbe}: an artifact and how to load it.
     *
     * @param artifact the artifact in the folder {@code repo}
     * @param mode {@code adhoc}, a resolving mode, or a resolving mode prefixed with {@link RuleFileXxeProbe#OWN}
     * @param compiler the Schematron compiler for a {@code .sch} loaded in a resolving mode, otherwise
     *            <code>null</code>
     */
    private record Case(String artifact, String mode, String compiler) {

        static Case adhoc(final String artifact) {
            return new Case(artifact, RuleFileXxeProbe.ADHOC, null);
        }

        static Case of(final String artifact, final String mode) {
            return new Case(artifact, mode, null);
        }

        List<String> args() {
            return this.compiler == null ? List.of(this.artifact, this.mode) : List.of(this.artifact, this.mode, this.compiler);
        }

        @Override
        public String toString() {
            return String.join(" ", args());
        }
    }

    /**
     * Runs {@link RuleFileXxeProbe} in a fresh JVM with the class path of this test.
     *
     * @param run the artifact and how to load it
     * @return what the probe printed
     */
    private String probe(final Case run) throws IOException, InterruptedException {
        final List<String> command = new ArrayList<>(List.of(Path.of(System.getProperty("java.home"), "bin", "java").toString(), "-cp",
                System.getProperty("java.class.path"), RuleFileXxeProbe.class.getName(), this.files.toString()));
        command.addAll(run.args());
        final Process process = new ProcessBuilder(command).redirectErrorStream(true).start();
        final String output = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        assertThat(process.waitFor(2, TimeUnit.MINUTES)).as("probe finished").isTrue();
        return output;
    }

    private List<String> probeAll(final List<Case> cases) throws Exception {
        final ExecutorService pool = Executors.newFixedThreadPool(4);
        try {
            final List<Future<String>> outputs = new ArrayList<>();
            for (final Case run : cases) {
                outputs.add(pool.submit(() -> probe(run)));
            }
            final List<String> ret = new ArrayList<>();
            for (final Future<String> output : outputs) {
                ret.add(output.get(3, TimeUnit.MINUTES));
            }
            return ret;
        } finally {
            pool.shutdownNow();
        }
    }

    @Test
    public void testADoctypeInARuleFileIsRejectedByTheFirstRunOfAJvm() throws Exception {
        // the way the CLI runs them, in the default resolving mode
        final List<Case> cases = new ArrayList<>(
                List.of(Case.adhoc("xslt2/xxe-main.sch"), Case.adhoc("xslt2/xxe-inc.sch"), Case.adhoc("xxe-text.xsl"),
                        Case.adhoc("xxe-include.xsl"), Case.adhoc("xslt2/xxe-xslinc.sch"), Case.adhoc("xxe-document.xsl")));
        // every resolving mode and compiler, with the shared processor and with a processor of its own, which is not
        // hardened by ProcessorProvider
        for (final String base : new String[] { "STRICT_RELATIVE", "STRICT_LOCAL", "ALLOW_REMOTE" }) {
            for (final String mode : new String[] { base, RuleFileXxeProbe.OWN + base }) {
                cases.add(Case.of("xxe-text.xsl", mode));
                cases.add(Case.of("xxe-include.xsl", mode));
                for (final String compiler : new String[] { SchXsltCompiler.COMPILER_ID, IsoSchematronCompiler.COMPILER_ID }) {
                    cases.add(new Case("xslt2/xxe-main.sch", mode, compiler));
                    cases.add(new Case("xslt2/xxe-inc.sch", mode, compiler));
                }
                cases.add(new Case("xslt2/xxe-xslinc.sch", mode, SchXsltCompiler.COMPILER_ID));
                cases.add(new Case("xslt3/xxe-main.sch", mode, SchXslt2Compiler.COMPILER_ID));
                cases.add(new Case("xslt3/xxe-inc.sch", mode, SchXslt2Compiler.COMPILER_ID));
            }
        }
        // a document read while the rule set runs, and a module from the class path, which is not in the repository and
        // so only reachable where the repository does not confine
        for (final String mode : new String[] { "STRICT_RELATIVE", "STRICT_LOCAL", "ALLOW_REMOTE" }) {
            cases.add(Case.of("xxe-document.xsl", RuleFileXxeProbe.OWN + mode));
        }
        for (final String mode : new String[] { "STRICT_LOCAL", "ALLOW_REMOTE" }) {
            cases.add(Case.of("xxe-classpath.xsl", mode));
            cases.add(Case.of("xxe-classpath.xsl", RuleFileXxeProbe.OWN + mode));
        }
        // a processor whose own resolver answers nothing: Saxon falls back to its direct resolution, which would parse
        // with the reader of the processor
        for (final String base : new String[] { "STRICT_RELATIVE", "STRICT_LOCAL", "ALLOW_REMOTE" }) {
            final String mode = RuleFileXxeProbe.OWN_NULL + base;
            cases.add(Case.of("xxe-include.xsl", mode));
            cases.add(Case.of("xxe-document.xsl", mode));
            cases.add(new Case("xslt2/xxe-inc.sch", mode, IsoSchematronCompiler.COMPILER_ID));
            cases.add(new Case("xslt2/xxe-xslinc.sch", mode, SchXsltCompiler.COMPILER_ID));
            if (!"STRICT_RELATIVE".equals(base)) {
                cases.add(Case.of("xxe-classpath.xsl", mode));
            }
        }

        final List<String> outputs = probeAll(cases);
        final SoftAssertions softly = new SoftAssertions();
        for (int i = 0; i < cases.size(); i++) {
            // rejected because of the DOCTYPE, with nothing of the file in the output
            softly.assertThat(outputs.get(i)).as(cases.get(i).toString()).doesNotContain("TOPSECRET").doesNotContain("LOADED:")
                    .containsAnyOf("REJECTED", PrepareRulesAction.CODE_RULE_PREPARE_ERROR, ApplyRulesAction.CODE_RULE_ENGINE_ERROR)
                    .containsIgnoringCase("DOCTYPE");
        }
        softly.assertAll();
    }

    @Test
    public void testARuleFileWithoutDoctypeStillWorksInTheFirstRunOfAJvm() throws Exception {
        // the transpilers parse their own stylesheets with the hardened parser as well
        final List<Case> cases = List.of(Case.adhoc("xslt2/plain.sch"),
                new Case("xslt2/plain.sch", "STRICT_LOCAL", IsoSchematronCompiler.COMPILER_ID),
                new Case("xslt3/plain.sch", "STRICT_LOCAL", SchXslt2Compiler.COMPILER_ID),
                new Case("xslt2/plain.sch", RuleFileXxeProbe.OWN + "ALLOW_REMOTE", SchXsltCompiler.COMPILER_ID),
                new Case("xslt2/plain.sch", RuleFileXxeProbe.OWN_NULL + "STRICT_LOCAL", IsoSchematronCompiler.COMPILER_ID),
                Case.of("plain-include.xsl", RuleFileXxeProbe.OWN_NULL + "ALLOW_REMOTE"));

        final List<String> outputs = probeAll(cases);
        for (int i = 0; i < cases.size(); i++) {
            assertThat(outputs.get(i)).as(cases.get(i).toString()).contains("GOT:foo").doesNotContain("REJECTED");
        }
    }
}
