package org.kosit.validator.impl.xml;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.IOException;
import java.net.URI;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.List;
import java.util.UUID;
import java.util.jar.JarOutputStream;
import java.util.stream.Stream;
import java.util.zip.ZipEntry;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.kosit.schematron.ContentRepository;
import org.kosit.schematron.resolve.StrictRelativeResolvingStrategy;
import org.kosit.validator.TestHelper;

/**
 * #239: the XML Schema includes and imports of a repository with the default resolving mode STRICT_RELATIVE are
 * confined to the repository - and the multi file schema sets of UBL and CII still load, from a folder and from a jar.
 * The schema sets are those of the e2e repository of this checkout.
 *
 * @author Andreas Schmitz
 */
public class StandardSchemaSetsTest {

    private static final List<String> SCHEMA_SETS = List.of("resources/ubl/2.1/xsd/maindoc/UBL-Invoice-2.1.xsd",
            "resources/ubl/2.1/xsd/maindoc/UBL-CreditNote-2.1.xsd", "resources/cii/16b/xsd/CrossIndustryInvoice_100pD16B.xsd");

    private Path repository;

    @BeforeEach
    public void setup() {
        final Path moduleDir = Paths.get("").toAbsolutePath();
        this.repository = (moduleDir.endsWith("core") ? moduleDir.getParent() : moduleDir).resolve("e2e/comparison/input/repository");
        assertThat(this.repository.resolve("resources")).as("the e2e repository of this checkout").isDirectory();
    }

    @Test
    public void testUblAndCiiLoadFromAFolder() {
        final ContentRepository contentRepository = new ContentRepository(TestHelper.getTestProcessor(),
                new StrictRelativeResolvingStrategy(), this.repository.toUri());

        for (final String schema : SCHEMA_SETS) {
            assertThat(contentRepository.createSchema(URI.create(schema))).as(schema).isNotNull();
        }
    }

    @Test
    public void testUblAndCiiLoadFromAJar() throws IOException {
        // the JDK keeps a jar opened through a jar: URL open, and Windows does not delete an open file, so the jar
        // lives in the build folder instead of a temporary folder
        final Path jar = Files.createDirectories(Path.of("target", "standard-schema-sets", UUID.randomUUID().toString()))
                .resolve("repository.jar").toAbsolutePath();
        try ( final JarOutputStream out = new JarOutputStream(Files.newOutputStream(jar));
              final Stream<Path> files = Files.walk(this.repository.resolve("resources")) ) {
            for (final Path file : files.filter(f -> f.toString().endsWith(".xsd")).toList()) {
                out.putNextEntry(new ZipEntry("repository/" + this.repository.relativize(file).toString().replace('\\', '/')));
                out.write(Files.readAllBytes(file));
                out.closeEntry();
            }
        }
        final ContentRepository contentRepository = new ContentRepository(TestHelper.getTestProcessor(),
                new StrictRelativeResolvingStrategy(true), URI.create("jar:" + jar.toUri() + "!/repository/"));

        for (final String schema : SCHEMA_SETS) {
            assertThat(contentRepository.createSchema(URI.create(schema))).as(schema).isNotNull();
        }
    }
}
