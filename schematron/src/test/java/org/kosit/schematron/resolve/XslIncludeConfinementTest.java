package org.kosit.schematron.resolve;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.kosit.schematron.resolve.ReproductionFiles.entry;
import static org.kosit.schematron.resolve.ReproductionFiles.repository;
import static org.kosit.schematron.resolve.ReproductionFiles.variable;
import static org.kosit.schematron.resolve.ReproductionFiles.xslWith;

import java.io.IOException;
import java.net.URI;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.jar.JarOutputStream;

import javax.xml.transform.TransformerException;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.schematron.ContentRepository;

/**
 * #237: an <code>xsl:include</code> or <code>xsl:import</code> of a repository with the default resolving mode
 * {@link ResolvingMode#STRICT_RELATIVE} can not leave the repository, also not with an absolute URI containing
 * {@code ..} or {@code %2e%2e}. The files {@code include-dots.xsl}, {@code import-dots.xsl} and {@code include-pct.xsl}
 * are {@code imp-dots.xsl}, {@code impt-dots.xsl} and {@code imp-pct.xsl} of the issue.
 *
 * @author Andreas Schmitz
 */
public class XslIncludeConfinementTest {

    @TempDir
    private Path folder;

    private ReproductionFiles files;

    @BeforeEach
    public void setup() throws IOException {
        this.files = new ReproductionFiles(this.folder);
        this.files.write("outside.xsl", variable("OUTSIDE-IMPORT"));
        this.files.write("repo/include-rel.xsl", xslWith("<xsl:include href=\"../outside.xsl\"/>"));
        this.files.write("repo/include-query.xsl", xslWith("<xsl:include href=\"nothere?/../../outside.xsl\"/>"));
        this.files.write("repo/include-dots.xsl", xslWith("<xsl:include href=\"" + this.files.absolute("repo/../outside.xsl") + "\"/>"));
        this.files.write("repo/import-dots.xsl", xslWith("<xsl:import href=\"" + this.files.absolute("repo/../outside.xsl") + "\"/>"));
        this.files.write("repo/include-pct.xsl", xslWith("<xsl:include href=\"" + this.files.absolute("repo/%2e%2e/outside.xsl") + "\"/>"));
        // within the repository, relative and absolute with dot segments that stay inside
        Files.createDirectories(this.files.repo().resolve("sub"));
        this.files.write("repo/lib/inner.xsl", variable("INSIDE-IMPORT"));
        this.files.write("repo/include-in.xsl", xslWith("<xsl:include href=\"lib/inner.xsl\"/>"));
        this.files.write("repo/import-in-dots.xsl",
                xslWith("<xsl:import href=\"" + this.files.absolute("repo/sub/../lib/inner.xsl") + "\"/>"));
    }

    @Test
    public void testXslIncludesAndImportsOutsideTheRepositoryAreRejected() {
        final ContentRepository repository = this.files.strictRelative();

        for (final String artifact : new String[] { "include-rel.xsl", "include-query.xsl", "include-dots.xsl", "import-dots.xsl",
                "include-pct.xsl" }) {
            assertThatThrownBy(() -> repository.loadXsltScript(URI.create(artifact))).as(artifact)
                    .isInstanceOf(IllegalStateException.class);
        }
    }

    @Test
    public void testXslIncludesAndImportsInsideTheRepositoryStillWork() throws Exception {
        // Path#toUri gives file:///C:/... on Windows, File#toURI gives file:/C:/...; both name the same repository
        for (final URI base : new URI[] { this.files.repo().toUri(), this.files.repo().toFile().toURI() }) {
            final ContentRepository repository = repository(new StrictRelativeResolvingStrategy(), base);
            assertThat(this.files.run(repository.loadXsltScript(URI.create("include-in.xsl")))).contains("LEAK:INSIDE-IMPORT");
            assertThat(this.files.run(repository.loadXsltScript(URI.create("import-in-dots.xsl")))).contains("LEAK:INSIDE-IMPORT");
        }
    }

    @Test
    public void testXslIncludesInsideAJarRepository() throws Exception {
        final Path jar = ReproductionFiles.jar("rules.jar");
        try ( final JarOutputStream out = new JarOutputStream(Files.newOutputStream(jar)) ) {
            entry(out, "outside.xsl", variable("OUTSIDE-IMPORT"));
            entry(out, "repository/lib/inner.xsl", variable("INSIDE-IMPORT"));
            entry(out, "repository/include-in.xsl", xslWith("<xsl:include href=\"lib/inner.xsl\"/>"));
            entry(out, "repository/include-rel.xsl", xslWith("<xsl:include href=\"../outside.xsl\"/>"));
            entry(out, "repository/import-dots.xsl", xslWith("<xsl:import href=\"jar:" + jar.toUri() + "!/repository/../outside.xsl\"/>"));
            entry(out, "repository/include-dots.xsl",
                    xslWith("<xsl:include href=\"jar:" + jar.toUri() + "!/repository/../outside.xsl\"/>"));
            entry(out, "repository/include-pct.xsl",
                    xslWith("<xsl:include href=\"jar:" + jar.toUri() + "!/repository/%2e%2e/outside.xsl\"/>"));
        }
        final URI base = ReproductionFiles.repositoryIn(jar);

        final ContentRepository inArchive = repository(new StrictRelativeResolvingStrategy(true), base);
        assertThat(this.files.run(inArchive.loadXsltScript(URI.create("include-in.xsl")))).contains("LEAK:INSIDE-IMPORT");
        for (final String artifact : new String[] { "include-rel.xsl", "include-dots.xsl", "import-dots.xsl", "include-pct.xsl" }) {
            assertThatThrownBy(() -> inArchive.loadXsltScript(URI.create(artifact))).as(artifact).isInstanceOf(IllegalStateException.class);
        }

        // reaching into an archive is opt in, also with an absolute archive URI
        final ContentRepository notInArchive = repository(new StrictRelativeResolvingStrategy(false), base);
        assertThatThrownBy(() -> notInArchive.loadXsltScript(URI.create("include-in.xsl"))).isInstanceOf(IllegalStateException.class);
        assertThatThrownBy(() -> new RelativeUriResolver(base, false).resolve(base + "include-in.xsl", base.toString()))
                .isInstanceOf(TransformerException.class);
    }
}
