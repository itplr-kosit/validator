package org.kosit.validator.config;

import static org.assertj.core.api.Assertions.assertThat;
import static org.kosit.validator.config.ConfigurationBuilder.schema;

import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.nio.file.Files;
import java.nio.file.Path;

import javax.xml.validation.Schema;

import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.schematron.ContentRepository;
import org.kosit.schematron.resolve.ResolvingMode;
import org.kosit.schematron.resolve.StrictRelativeResolvingStrategy;
import org.kosit.validator.TestHelper;
import org.kosit.validator.scenario.v2.ResourceType;
import org.kosit.validator.testdata.TestResources;

import net.sf.saxon.lib.ResourceResolver;

/**
 * Tests {@link SchemaBuilder}.
 *
 * @author Andreas Penski
 */
public class SchemaBuilderTest {

    @Test
    public void testBuildSchema() {
        final SchemaBuilder builder = schema(TestResources.Simple.SCHEMA);
        final var result = builder.build(TestHelper.createContentRepository());
        assertThat(result).isNotNull();
        assertThat(result.isValid()).isTrue();
    }

    @Test
    public void testNoConfiguration() {
        final SchemaBuilder builder = schema("no-config");
        final var result = builder.build(TestHelper.createContentRepository());
        assertThat(result).isNotNull();
        assertThat(result.isValid()).isFalse();
    }

    @Test
    public void testBuildNamedSchema() {
        final SchemaBuilder builder = schema("myname").schemaLocation(TestResources.Simple.SCHEMA);
        final var result = builder.build(TestHelper.createContentRepository());
        assertThat(result).isNotNull();
        assertThat(result.isValid()).isTrue();
        assertThat(result.getObject().validationResult().getResource().stream().map(ResourceType::getName)).contains("myname");
    }

    @Test
    public void testInvalidSchema() {
        final SchemaBuilder builder = schema("myname").schemaLocation(TestResources.Simple.SCHEMA_INVALID);
        final var result = builder.build(TestHelper.createContentRepository());
        assertThat(result).isNotNull();
        assertThat(result.isValid()).isFalse();
    }

    @Test
    public void testNonExisting() {
        final SchemaBuilder builder = schema("myname").schemaLocation(TestResources.Simple.REPOSITORY_URI.resolve("doesNotExist.xsd"));
        final var result = builder.build(TestHelper.createContentRepository());
        assertThat(result).isNotNull();
        assertThat(result.isValid()).isFalse();
    }

    @Test
    public void testPath(@TempDir final Path tempDir) throws IOException {
        // a Path can only address a real file, so the schema is materialized in an own repository - the shared test
        // data is not necessarily an unpacked directory
        final Path schemaFile = tempDir.resolve("simple.xsd");
        try ( final InputStream in = TestResources.Simple.SCHEMA.toURL().openStream() ) {
            Files.write(schemaFile, in.readAllBytes());
        }
        final ContentRepository repository = new ContentRepository(TestHelper.getTestProcessor(),
                ResolvingMode.STRICT_RELATIVE.getStrategy(), tempDir.toUri());

        final SchemaBuilder builder = schema("myname").schemaLocation(schemaFile);
        final var result = builder.build(repository);
        assertThat(result).isNotNull();
        assertThat(result.isValid()).isTrue();
    }

    @Test
    public void testIncludeOutsideTheRepositoryIsAnError(@TempDir final Path tempDir) throws IOException {
        final Path repositoryPath = Files.createDirectory(tempDir.resolve("repository"));
        Files.writeString(tempDir.resolve("outside.xsd"),
                "<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\"><xs:element name=\"foo\"/></xs:schema>");
        Files.writeString(repositoryPath.resolve("main.xsd"),
                "<xs:schema xmlns:xs=\"http://www.w3.org/2001/XMLSchema\"><xs:include schemaLocation=\"../outside.xsd\"/></xs:schema>");
        final ContentRepository repository = new ContentRepository(TestHelper.getTestProcessor(),
                ResolvingMode.STRICT_RELATIVE.getStrategy(), repositoryPath.toUri());

        final var result = schema("myname").schemaLocation("main.xsd").build(repository);
        assertThat(result.isValid()).isFalse();
        assertThat(result.getErrors()).anyMatch(e -> e.contains("is not within the repository"));
    }

    @Test
    public void testAnUnexpectedExceptionOfAStrategyIsAnError() {
        final ContentRepository repository = new ContentRepository(TestHelper.getTestProcessor(), new StrictRelativeResolvingStrategy() {

            @Override
            public ResourceResolver createResourceResolver(final URI repositoryURI) {
                return _ -> {
                    throw new UnsupportedOperationException("unexpected");
                };
            }
        }, TestResources.Simple.REPOSITORY_URI);

        final var result = schema("myname").schemaLocation("simple.xsd").build(repository);
        assertThat(result.isValid()).isFalse();
        assertThat(result.getErrors()).anyMatch(e -> e.contains("unexpected"));
    }

    @Test
    public void testStringLocation() {
        final SchemaBuilder builder = schema("myname").schemaLocation("simple.xsd");
        final var result = builder.build(TestHelper.createContentRepository());
        assertThat(result).isNotNull();
        assertThat(result.isValid()).isTrue();
    }

    @Test
    public void testPrecompiled() {
        final ContentRepository repository = TestHelper.createContentRepository();
        final Schema schema = repository.createSchema(TestResources.Simple.SCHEMA);

        final SchemaBuilder builder = schema("myname").schema(schema);
        final var result = builder.build(repository);
        assertThat(result).isNotNull();
        assertThat(result.isValid()).isTrue();
    }
}
