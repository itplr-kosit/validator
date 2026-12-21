package org.kosit.schematron.resolve;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.kosit.schematron.resolve.ReproductionFiles.XSL;

import java.io.IOException;
import java.net.URI;
import java.nio.file.Path;

import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.schematron.ContentRepository;
import org.kosit.validator.testdata.CountingHttpServer;

import net.sf.saxon.s9api.Processor;
import net.sf.saxon.s9api.SaxonApiException;

/**
 * #235 per resolving mode, on the rule sets a {@link ContentRepository} loads for a run: what <code>document()</code>
 * and <code>unparsed-text()</code> may read while the rule set runs. The pipeline for the default mode is tested in the
 * core module.
 *
 * @author Andreas Schmitz
 */
public class DocumentFunctionConfinementTest {

    @TempDir
    private Path folder;

    private ReproductionFiles files;

    private CountingHttpServer http;

    @BeforeEach
    public void setup() throws IOException {
        this.files = new ReproductionFiles(this.folder);
        this.http = CountingHttpServer.start("<s>OUTSIDE-HTTPXML</s>");
        this.files.write("secret.xml", "<s>TOPSECRET-XML</s>");
        this.files.write("secret.txt", "TOPSECRET-TXT");
        this.files.write("repo/data/inside.txt", "INSIDE-TXT");
        this.files.write("repo/doc-abs.xsl", leak("document('" + this.files.absolute("secret.xml") + "')"));
        this.files.write("repo/http.xsl", leak("document('" + this.http.uri("remote.xml") + "')"));
        this.files.write("repo/text-dots.xsl", leak("unparsed-text('" + this.files.absolute("repo/../secret.txt") + "')"));
        this.files.write("repo/text-http.xsl", leak("unparsed-text('" + this.http.uri("remote.txt") + "')"));
        this.files.write("repo/text-in.xsl", leak("unparsed-text('data/inside.txt')"));
    }

    @AfterEach
    public void tearDown() {
        this.http.close();
    }

    private static String leak(final String expression) {
        return "<xsl:stylesheet xmlns:xsl=\"" + XSL + "\" version=\"2.0\"><xsl:template match=\"/\"><out>LEAK:<xsl:value-of select=\""
                + expression + "\"/></out></xsl:template></xsl:stylesheet>";
    }

    private ContentRepository repository(final Processor processor, final ResolvingConfigurationStrategy strategy) {
        return new ContentRepository(processor, strategy, this.files.repo().toUri());
    }

    @Test
    public void testStrictLocalReadsLocalFilesOnly() throws SaxonApiException {
        final ContentRepository repository = ReproductionFiles.repository(new StrictLocalResolvingStrategy(), this.files.repo().toUri());

        // STRICT_LOCAL is not bound to the repository, but to the local file system
        assertThat(this.files.run(repository.loadXsltRuleSet(URI.create("doc-abs.xsl")))).contains("LEAK:TOPSECRET-XML");
        assertThatThrownBy(() -> this.files.run(repository.loadXsltRuleSet(URI.create("http.xsl")))).isInstanceOf(SaxonApiException.class)
                .hasStackTraceContaining("is not a local file");
        // the shared processor refuses every unparsed-text(); the confinement does not lift that
        assertThatThrownBy(() -> this.files.run(repository.loadXsltRuleSet(URI.create("text-dots.xsl"))))
                .hasStackTraceContaining("Resolving is not allowed");
        assertThat(this.http.getRequestCount()).isZero();
    }

    @Test
    public void testUnparsedTextIsConfinedWithAProcessorOfItsOwn() throws SaxonApiException {
        // a library user may bring a processor that reads text over the network; the confinement applies there as well
        final Processor processor = new Processor(false);
        final ContentRepository strictLocal = repository(processor, new StrictLocalResolvingStrategy());
        assertThat(this.files.run(strictLocal.loadXsltRuleSet(URI.create("text-dots.xsl")))).contains("LEAK:TOPSECRET-TXT");
        assertThatThrownBy(() -> this.files.run(strictLocal.loadXsltRuleSet(URI.create("text-http.xsl"))))
                .isInstanceOf(SaxonApiException.class).hasStackTraceContaining("is not a local file");

        final ContentRepository strictRelative = repository(processor, new StrictRelativeResolvingStrategy());
        assertThat(this.files.run(strictRelative.loadXsltRuleSet(URI.create("text-in.xsl")))).contains("LEAK:INSIDE-TXT");
        assertThatThrownBy(() -> this.files.run(strictRelative.loadXsltRuleSet(URI.create("text-dots.xsl"))))
                .isInstanceOf(SaxonApiException.class).hasStackTraceContaining("not within the repository");
        assertThat(this.http.getRequestCount()).isZero();
    }

    @Test
    public void testAllowRemoteOnlyHardensWhatTheRuleSetReads() {
        final ContentRepository repository = ReproductionFiles.repository(new RemoteResolvingStrategy(), this.files.repo().toUri());

        // nothing decides what may be read, the rule set only gets the hardened reader
        assertThat(repository.loadXsltRuleSet(URI.create("http.xsl")).resourceResolver()).isInstanceOf(HardeningResourceResolver.class);
    }
}
