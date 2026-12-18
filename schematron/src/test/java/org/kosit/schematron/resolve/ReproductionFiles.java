package org.kosit.schematron.resolve;

import java.io.IOException;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.UUID;
import java.util.jar.JarOutputStream;
import java.util.zip.ZipEntry;

import javax.xml.transform.stream.StreamSource;

import org.kosit.schematron.ContentRepository;
import org.kosit.schematron.XsltRuleSet;
import org.kosit.schematron.TestHelper;

import net.sf.saxon.s9api.SaxonApiException;
import net.sf.saxon.s9api.XdmDestination;
import net.sf.saxon.s9api.XsltExecutable;
import net.sf.saxon.s9api.XsltTransformer;

/**
 * The reproduction files of the security issues about the repository confinement, written to a folder at runtime - the
 * folder called {@code /path/to/files} in the issues, with the repository in its subfolder {@code repo}. Files that
 * need an absolute URI get the real path of the folder.
 *
 * @author Andreas Schmitz
 */
final class ReproductionFiles {

    static final String XSL = "http://www.w3.org/1999/XSL/Transform";

    static final String SCH = "http://purl.oclc.org/dsdl/schematron";

    private final Path files;

    private final Path repo;

    /**
     * @param files the folder to write to, usually a {@code @TempDir}
     * @throws IOException if the folder can not be written
     */
    ReproductionFiles(final Path files) throws IOException {
        this.files = files;
        this.repo = Files.createDirectories(files.resolve("repo"));
        write("in.xml", "<foo/>");
    }

    Path repo() {
        return this.repo;
    }

    void write(final String path, final String content) throws IOException {
        final Path file = this.files.resolve(path);
        Files.createDirectories(file.getParent());
        Files.writeString(file, content, StandardCharsets.UTF_8);
    }

    /**
     * @return the content of a file below the folder
     */
    String read(final String path) throws IOException {
        return Files.readString(this.files.resolve(path), StandardCharsets.UTF_8);
    }

    /**
     * @return the absolute URI of a path below the folder, with its dot segments kept as they are
     */
    String absolute(final String path) {
        return this.files.toUri() + path;
    }

    /**
     * @return a content repository for the folder {@code repo} with the default resolving mode STRICT_RELATIVE
     */
    ContentRepository strictRelative() {
        return repository(new StrictRelativeResolvingStrategy(), this.repo.toUri());
    }

    static ContentRepository repository(final ResolvingConfigurationStrategy strategy, final URI repository) {
        return new ContentRepository(TestHelper.getTestProcessor(), strategy, repository);
    }

    /**
     * The JDK keeps a jar opened through a <code>jar:</code> URL open in its cache, and Windows does not delete an open
     * file, so the jars of these tests live in the build folder instead of the temporary folder.
     *
     * @param name the file name of the jar
     * @return a path for a new jar. Never {@code null}.
     * @throws IOException if the folder can not be created
     */
    static Path jar(final String name) throws IOException {
        return Files.createDirectories(Path.of("target", "repository-confinement", UUID.randomUUID().toString())).resolve(name)
                .toAbsolutePath();
    }

    /**
     * @return the repository {@code repository/} inside the passed jar
     */
    static URI repositoryIn(final Path jar) {
        return URI.create("jar:" + jar.toUri() + "!/repository/");
    }

    static void entry(final JarOutputStream out, final String name, final String content) throws IOException {
        out.putNextEntry(new ZipEntry(name));
        out.write(content.getBytes(StandardCharsets.UTF_8));
        out.closeEntry();
    }

    /**
     * @return an XML Schema with the passed content
     */
    static String xsd(final String content) {
        return xsd("", content);
    }

    /**
     * @param attributes further attributes of {@code xs:schema}, each with a leading space
     * @return an XML Schema with the passed content
     */
    static String xsd(final String attributes, final String content) {
        return "<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\"" + attributes + ">" + content + "</xs:schema>";
    }

    /**
     * An XSLT that reports the variable {@code $v}, which the passed declaration has to bring in.
     */
    static String xslWith(final String declaration) {
        return "<xsl:stylesheet xmlns:xsl=\"" + XSL + "\" xmlns:svrl=\"http://purl.oclc.org/dsdl/svrl\" version=\"2.0\">" + declaration
                + "<xsl:template match=\"/\"><svrl:schematron-output><svrl:fired-rule context=\"/\"/>"
                + "<svrl:failed-assert test=\"x\" location=\"/\"><svrl:text>LEAK:<xsl:value-of select=\"$v\"/></svrl:text>"
                + "</svrl:failed-assert></svrl:schematron-output></xsl:template></xsl:stylesheet>";
    }

    /**
     * An XSLT module declaring the variable {@code $v}.
     */
    static String variable(final String value) {
        return "<xsl:stylesheet xmlns:xsl=\"" + XSL + "\" version=\"2.0\"><xsl:variable name=\"v\" select=\"'" + value
                + "'\"/></xsl:stylesheet>";
    }

    /**
     * Runs a compiled rule set on {@code in.xml}.
     *
     * @return the string value of the output
     */
    String run(final XsltExecutable executable) throws SaxonApiException {
        return run(executable.load());
    }

    /**
     * Runs a rule set loaded for a run, with its resolver, on {@code in.xml}.
     *
     * @return the string value of the output
     */
    String run(final XsltRuleSet rules) throws SaxonApiException {
        return run(rules.load());
    }

    private String run(final XsltTransformer transformer) throws SaxonApiException {
        transformer.setSource(new StreamSource(this.files.resolve("in.xml").toFile()));
        final XdmDestination destination = new XdmDestination();
        transformer.setDestination(destination);
        transformer.transform();
        return destination.getXdmNode().getStringValue();
    }
}
