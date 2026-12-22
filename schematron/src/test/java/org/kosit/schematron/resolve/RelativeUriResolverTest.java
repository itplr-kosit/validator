package org.kosit.schematron.resolve;

import static org.assertj.core.api.Assertions.assertThat;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.io.IOException;
import java.io.Reader;
import java.net.URI;
import java.net.URISyntaxException;
import java.net.URL;

import javax.xml.transform.Source;
import javax.xml.transform.TransformerException;
import javax.xml.transform.URIResolver;

import org.junit.jupiter.api.Test;
import org.kosit.base.uri.UriHelper;
import org.kosit.validator.testdata.TestData;
import org.kosit.validator.testdata.TestResources;

import net.sf.saxon.Configuration;
import net.sf.saxon.lib.ResourceRequest;
import net.sf.saxon.trans.XPathException;

/**
 * Tests the URI resolver that should resolve relatively.
 *
 * @author Andreas Penski
 */
public class RelativeUriResolverTest {

    private static final URI BASE;

    static {
        try {
            BASE = RelativeUriResolver.class.getResource("/examples/simple/").toURI();
        } catch (final URISyntaxException e) {
            throw new IllegalStateException(e);
        }
    }

    private URIResolver resolver = new RelativeUriResolver(BASE, true);

    @Test
    public void testSuccess() throws TransformerException {
        final Source resource = this.resolver.resolve("scenarios.xml", BASE.toASCIIString());
        assertThat(resource).isNotNull();
    }

    @Test
    public void testNotExisting() {
        assertThrows(TransformerException.class, () -> this.resolver.resolve("ubl-0001", BASE.toASCIIString()));
    }

    @Test
    public void testOutOfPath() {
        assertThrows(TransformerException.class, () -> this.resolver.resolve("../results/report.xml", BASE.toASCIIString()));
    }

    @Test
    public void testUnparsedTextIsConfined() throws IOException, XPathException {
        final RelativeUriResolver relative = new RelativeUriResolver(BASE, true);
        final Configuration config = new Configuration();

        try ( final Reader reader = relative.resolve(UriHelper.resolve(BASE, "scenarios.xml", true), "UTF-8", config) ) {
            assertThat(reader.read()).isNotEqualTo(-1);
        }
        for (final String outside : new String[] { "../results/report.xml", "%2e%2e/results/report.xml" }) {
            assertThrows(XPathException.class, () -> relative.resolve(URI.create(BASE + outside), "UTF-8", config), outside);
        }
    }

    @Test
    public void testUnparsedTextInAnArchiveIsConfined() throws IOException, XPathException {
        final URI jarBase = TestResources.getJarRepository();
        final RelativeUriResolver relative = new RelativeUriResolver(jarBase, true);
        final Configuration config = new Configuration();

        try ( final Reader reader = relative.resolve(UriHelper.resolve(jarBase, "some.txt", true), "UTF-8", config) ) {
            assertThat(reader.read()).isNotEqualTo(-1);
        }
        // the scenarios exist in the archive, one level above the repository
        for (final String outside : new String[] { "../scenarios.xml", "%2e%2e/scenarios.xml", "sub/../../scenarios.xml" }) {
            assertThrows(XPathException.class, () -> relative.resolve(URI.create(jarBase + outside), "UTF-8", config), outside);
        }
        // without reaching into archives the repository is a single opaque resource, so nothing is within it
        assertThrows(XPathException.class,
                () -> new RelativeUriResolver(jarBase).resolve(URI.create(jarBase + "some.txt"), "UTF-8", config));
    }

    @Test
    public void testWithoutBase() throws TransformerException {
        final RelativeUriResolver relative = new RelativeUriResolver(BASE, true);
        final String inside = UriHelper.resolve(BASE, "scenarios.xml", true).toString();

        // without a base only an absolute reference can be within the repository
        assertThat(relative.resolve(inside, null)).isNotNull();
        assertThrows(TransformerException.class, () -> relative.resolve("scenarios.xml", null));
        assertThrows(TransformerException.class, () -> relative.resolve(BASE + "%2e%2e/results/report.xml", null));

        // a resource request with the absolute URI only
        final ResourceRequest request = new ResourceRequest();
        request.uri = inside;
        assertThat(relative.resolve(request)).isNotNull();
        request.uri = BASE + "%2e%2e/results/report.xml";
        assertThrows(XPathException.class, () -> relative.resolve(request));
    }

    @Test
    public void testArchiveBaseIsNotResolvedByDefault() throws TransformerException {
        final URI jarBase = TestResources.getJarRepository();

        // reaching into an archive is opt in, and without it the reference stays relative and therefore outside
        assertThat(new RelativeUriResolver(jarBase, true).resolve("simple.xsd", jarBase.toASCIIString())).isNotNull();
        assertThrows(TransformerException.class, () -> new RelativeUriResolver(jarBase).resolve("simple.xsd", jarBase.toASCIIString()));
    }

    @Test
    public void testClasspathLocal() throws URISyntaxException, TransformerException {
        this.resolver = new RelativeUriResolver(RelativeUriResolver.class.getClassLoader().getResource("loading").toURI(), true);
        final URL moz = RelativeUriResolverTest.class.getClassLoader().getResource("loading/main.xsd");
        final Source resolved = this.resolver.resolve("./resources/reference.xsd", moz.toURI().toASCIIString());
        assertThat(resolved).isNotNull();
    }

    @Test
    public void testClasspathJAR() throws TransformerException {
        this.resolver = new RelativeUriResolver(TestData.inArchive("packaged"), true);
        final URI moz = TestData.inArchive("packaged/main.xsd");
        final Source resolved = this.resolver.resolve("./resources/reference.xsd", moz.toASCIIString());
        assertThat(resolved).isNotNull();
    }
}
