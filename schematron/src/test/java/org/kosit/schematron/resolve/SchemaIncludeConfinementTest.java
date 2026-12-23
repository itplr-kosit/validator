package org.kosit.schematron.resolve;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.kosit.schematron.resolve.ReproductionFiles.xsd;
import static org.kosit.schematron.resolve.ReproductionFiles.entry;
import static org.kosit.schematron.resolve.ReproductionFiles.repository;

import java.io.IOException;
import java.io.StringReader;
import java.net.URI;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.jar.JarOutputStream;

import javax.xml.transform.stream.StreamSource;

import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.schematron.ContentRepository;
import org.kosit.validator.testdata.CountingHttpServer;

import net.sf.saxon.lib.ResourceResolver;

/**
 * #239: <code>xs:include</code> and <code>xs:import</code> of an XML Schema in a repository with the default resolving
 * mode {@link ResolvingMode#STRICT_RELATIVE} can not load anything outside of the repository. The HTTP case points to a
 * local server that counts the requests it gets.
 *
 * @author Andreas Schmitz
 */
public class SchemaIncludeConfinementTest {

    @TempDir
    private Path folder;

    private ReproductionFiles files;

    private CountingHttpServer http;

    @BeforeEach
    public void setup() throws IOException {
        this.files = new ReproductionFiles(this.folder);
        this.http = CountingHttpServer.start(xsd("<xs:element name=\"foo\" type=\"xs:string\"/>"));

        this.files.write("outside.xsd", xsd("<xs:element name=\"foo\" type=\"xs:string\"/>"));
        this.files.write("outside-ns.xsd", xsd(" targetNamespace=\"urn:o\"", "<xs:element name=\"o\" type=\"xs:string\"/>"));
        this.files.write("repo/inc-rel.xsd", xsd("<xs:include schemaLocation=\"../outside.xsd\"/>"));
        this.files.write("repo/inc-abs.xsd", xsd("<xs:include schemaLocation=\"" + this.files.absolute("outside.xsd") + "\"/>"));
        this.files.write("repo/inc-dots.xsd",
                xsd("<xs:include schemaLocation=\"" + this.files.absolute("repo/%2e%2e/outside.xsd") + "\"/>"));
        this.files.write("repo/import-out.xsd",
                xsd(" xmlns:o=\"urn:o\"",
                        "<xs:import namespace=\"urn:o\" schemaLocation=\"../outside-ns.xsd\"/><xs:element name=\"foo\"><xs:complexType>"
                                + "<xs:sequence><xs:element ref=\"o:o\" minOccurs=\"0\"/></xs:sequence></xs:complexType></xs:element>"));
        this.files.write("repo/http.xsd", xsd("<xs:include schemaLocation=\"" + this.http.uri("remote.xsd") + "\"/>"));
        this.files.write("repo/redefine-out.xsd", xsd("<xs:redefine schemaLocation=\"../outside.xsd\"/>"));
        // a module within the repository that itself includes something outside
        this.files.write("repo/lib/nested.xsd", xsd("<xs:include schemaLocation=\"../../outside.xsd\"/>"));
        this.files.write("repo/nested-out.xsd", xsd("<xs:include schemaLocation=\"lib/nested.xsd\"/>"));
        this.files.write("repo/inc-missing.xsd", xsd("<xs:include schemaLocation=\"lib/missing.xsd\"/>"));
        // a multi file schema set within the repository
        this.files.write("repo/lib/types.xsd", xsd("<xs:simpleType name=\"t\"><xs:restriction base=\"xs:string\"/></xs:simpleType>"));
        this.files.write("repo/lib/ns.xsd", xsd(" targetNamespace=\"urn:i\"", "<xs:element name=\"i\" type=\"xs:string\"/>"));
        this.files.write("repo/set.xsd",
                xsd(" xmlns:i=\"urn:i\"", "<xs:include schemaLocation=\"lib/types.xsd\"/>"
                        + "<xs:import namespace=\"urn:i\" schemaLocation=\"lib/ns.xsd\"/><xs:element name=\"foo\"><xs:complexType>"
                        + "<xs:sequence><xs:element ref=\"i:i\" minOccurs=\"0\"/></xs:sequence><xs:attribute name=\"a\" type=\"t\"/>"
                        + "</xs:complexType></xs:element>"));
        // an import without schemaLocation has nothing to load
        this.files.write("repo/import-no-location.xsd",
                xsd("<xs:import namespace=\"urn:x\"/><xs:element name=\"foo\" type=\"xs:string\"/>"));
    }

    @AfterEach
    public void tearDown() {
        this.http.close();
    }

    @Test
    public void testSchemaIncludesAndImportsOutsideTheRepositoryAreRejected() {
        final ContentRepository repository = this.files.strictRelative();

        for (final String artifact : new String[] { "inc-rel.xsd", "inc-abs.xsd", "inc-dots.xsd", "import-out.xsd", "redefine-out.xsd",
                "nested-out.xsd", "http.xsd" }) {
            // rejected by the resolver, not by accessExternalSchema of the factory, and the message names the target
            assertThatThrownBy(() -> repository.createSchema(URI.create(artifact))).as(artifact)
                    .isInstanceOf(IllegalArgumentException.class).hasMessageContaining("is not within the repository")
                    .hasMessageContaining(artifact.equals("http.xsd") ? "remote.xsd" : "outside");
        }
        assertThat(this.http.getRequestCount()).isZero();
    }

    @Test
    public void testAMissingSchemaDocumentIsAnError() {
        // the factory alone only warns and skips the include, which would leave the schema incomplete
        assertThatThrownBy(() -> this.files.strictRelative().createSchema(URI.create("inc-missing.xsd")))
                .isInstanceOf(IllegalArgumentException.class).hasMessageContaining("lib/missing.xsd");
    }

    @Test
    public void testAnExternalDtdOfASchemaStaysRejected() throws IOException {
        // the resolver answers schema documents only, so the factory still refuses an external DTD, also one inside
        // the repository
        this.files.write("repo/x.dtd", "<!ELEMENT xs:schema ANY>");
        this.files.write("repo/doctype.xsd", "<!DOCTYPE xs:schema SYSTEM \"x.dtd\">" + xsd("<xs:element name=\"foo\"/>"));

        assertThatThrownBy(() -> this.files.strictRelative().createSchema(URI.create("doctype.xsd")))
                .isInstanceOf(IllegalArgumentException.class).hasStackTraceContaining("accessExternalDTD");
    }

    @Test
    public void testSchemaSetsInsideTheRepositoryStillLoad() throws Exception {
        final ContentRepository repository = this.files.strictRelative();

        repository.createSchema(URI.create("set.xsd")).newValidator()
                .validate(new StreamSource(new StringReader("<foo xmlns:i=\"urn:i\" a=\"x\"><i:i/></foo>")));
        assertThat(repository.createSchema(URI.create("import-no-location.xsd"))).isNotNull();
    }

    @Test
    public void testSchemaLocationsThatNeedEscapingStillLoad() throws Exception {
        // the factory escaped a schemaLocation itself; a space, a non ASCII letter or a backslash as separator must
        // still work within the repository, and an escaped one must not leave it
        this.files.write("repo/my lib/t\u00e4.xsd", xsd("<xs:element name=\"foo\" type=\"xs:string\"/>"));
        this.files.write("repo/space.xsd", xsd("<xs:include schemaLocation=\"my lib/t\u00e4.xsd\"/>"));
        this.files.write("repo/backslash.xsd", xsd("<xs:include schemaLocation=\"my lib\\t\u00e4.xsd\"/>"));
        this.files.write("repo/space-out.xsd", xsd("<xs:include schemaLocation=\"my lib/../../outside.xsd\"/>"));
        // a file path as written on this system, on Windows with drive letter and backslashes
        this.files.write("repo/path.xsd", xsd("<xs:include schemaLocation=\"" + this.files.repo().resolve("my lib/t\u00e4.xsd") + "\"/>"));
        this.files.write("repo/fragment.xsd", xsd("<xs:include schemaLocation=\"my lib/t\u00e4.xsd#x\"/>"));
        this.files.write("repo/query-out.xsd", xsd("<xs:include schemaLocation=\"nothere?/../../outside.xsd\"/>"));
        final ContentRepository repository = this.files.strictRelative();

        for (final String artifact : new String[] { "space.xsd", "backslash.xsd", "path.xsd", "fragment.xsd" }) {
            repository.createSchema(URI.create(artifact)).newValidator().validate(new StreamSource(new StringReader("<foo>x</foo>")));
        }
        for (final String artifact : new String[] { "space-out.xsd", "query-out.xsd" }) {
            assertThatThrownBy(() -> repository.createSchema(URI.create(artifact))).as(artifact)
                    .isInstanceOf(IllegalArgumentException.class).hasMessageContaining("is not within the repository");
        }
    }

    @Test
    public void testAVeryLongSchemaLocationIsRejected() throws IOException {
        this.files.write("repo/long.xsd", xsd("<xs:include schemaLocation=\"../" + "\u00e4".repeat(50_000) + ".xsd\"/>"));

        assertThatThrownBy(() -> this.files.strictRelative().createSchema(URI.create("long.xsd")))
                .isInstanceOf(IllegalArgumentException.class).hasMessageContaining("is not within the repository");
    }

    @Test
    public void testSchemaSetsInsideAJarRepositoryStillLoad() throws Exception {
        final Path jar = ReproductionFiles.jar("schemas.jar");
        try ( final JarOutputStream out = new JarOutputStream(Files.newOutputStream(jar)) ) {
            for (final String path : new String[] { "set.xsd", "lib/types.xsd", "lib/ns.xsd", "inc-rel.xsd" }) {
                entry(out, "repository/" + path, this.files.read("repo/" + path));
            }
            entry(out, "outside.xsd", this.files.read("outside.xsd"));
        }
        final ContentRepository repository = repository(new StrictRelativeResolvingStrategy(true), ReproductionFiles.repositoryIn(jar));

        assertThat(repository.createSchema(URI.create("set.xsd"))).isNotNull();
        assertThatThrownBy(() -> repository.createSchema(URI.create("inc-rel.xsd"))).isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("is not within the repository");
    }

    @Test
    public void testSchemaIncludesAreNotConfinedWithStrictLocalOrAllowRemote() {
        // only the default mode STRICT_RELATIVE confines the schema includes, the other modes stay as they are
        for (final ResolvingConfigurationStrategy strategy : new ResolvingConfigurationStrategy[] { new StrictLocalResolvingStrategy(),
                new RemoteResolvingStrategy() }) {
            assertThat(repository(strategy, this.files.repo().toUri()).createSchema(URI.create("inc-rel.xsd")))
                    .as(strategy.getClass().getSimpleName()).isNotNull();
        }
    }

    @Test
    public void testACustomSubclassWithAResolverOfItsOwnDecidesOnItsOwn() {
        final ContentRepository repository = repository(new StrictRelativeResolvingStrategy() {

            @Override
            public ResourceResolver createResourceResolver(final URI repositoryURI) {
                // a resolver of its own that finds the artifacts of the repository, but is no RelativeUriResolver
                return new RelativeUriResolver(repositoryURI)::resolve;
            }
        }, this.files.repo().toUri());

        // without a RelativeUriResolver nothing is set on the factory, which alone allows any local file
        assertThat(repository.createSchema(URI.create("inc-rel.xsd"))).isNotNull();
    }

    @Test
    public void testACustomSubclassOfStrictRelativeIsConfinedAsWell() {
        final ContentRepository repository = repository(new StrictRelativeResolvingStrategy() {
            // a custom strategy that only adds to the default one
        }, this.files.repo().toUri());

        assertThatThrownBy(() -> repository.createSchema(URI.create("inc-rel.xsd"))).isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("is not within the repository");
    }
}
