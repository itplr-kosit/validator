package org.kosit.schematron.resolve;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.io.StringReader;
import java.net.URI;
import java.nio.file.Path;

import javax.xml.transform.Source;
import javax.xml.transform.sax.SAXSource;
import javax.xml.transform.stream.StreamSource;

import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.kosit.base.xml.HardenedXmlReader;
import org.kosit.validator.testdata.CountingHttpServer;

import net.sf.saxon.Configuration;
import net.sf.saxon.lib.AugmentedSource;
import net.sf.saxon.lib.Feature;
import net.sf.saxon.lib.ResourceRequest;
import net.sf.saxon.trans.XPathException;

/**
 * Tests {@link HardeningResourceResolver}: it decides nothing about what may be read, it only makes sure that what is
 * read is parsed with a {@link HardenedXmlReader}.
 *
 * @author Andreas Schmitz
 */
public class HardeningResourceResolverTest {

    @TempDir
    private Path folder;

    private static ResourceRequest request(final String uri) {
        final ResourceRequest request = new ResourceRequest();
        request.uri = uri;
        request.relativeUri = uri;
        request.nature = ResourceRequest.XSLT_NATURE;
        return request;
    }

    private static void assertHardened(final Source source) {
        assertThat(source).isInstanceOfSatisfying(SAXSource.class,
                sax -> assertThat(sax.getXMLReader()).isInstanceOf(HardenedXmlReader.class));
    }

    @Test
    public void testTheAllowedProtocolsOfTheConfigurationStillHold() throws Exception {
        // what the wrapped resolver does not answer is resolved by the configuration, with its restrictions
        try ( final CountingHttpServer http = CountingHttpServer.start("<x/>") ) {
            final Configuration configuration = new Configuration();
            configuration.setConfigurationProperty(Feature.ALLOWED_PROTOCOLS, "file,classpath");
            final HardeningResourceResolver resolver = new HardeningResourceResolver(null, configuration);

            assertThatThrownBy(() -> resolver.resolve(request(http.uri("module.xsl").toString()))).isInstanceOf(XPathException.class)
                    .hasMessageContaining("prohibited");
            assertThat(http.getRequestCount()).isZero();
        }
    }

    @Test
    public void testWhatTheConfigurationResolvesIsHardenedAlsoAsAnAugmentedSource() throws XPathException {
        final Configuration configuration = new Configuration();
        // a resolver of the configuration that answers nothing: Saxon falls back to its direct resolution, whose
        // AugmentedSource carries the reader of the configuration
        configuration.setResourceResolver(request -> null);
        final String file = this.folder.toUri() + "a.xsl";

        assertHardened(new HardeningResourceResolver(null, configuration).resolve(request(file)));
        // and the same for an AugmentedSource the wrapped resolver hands back
        assertHardened(new HardeningResourceResolver(
                request -> AugmentedSource.makeAugmentedSource(new StreamSource(new StringReader("<a/>"), file)), configuration)
                        .resolve(request(file)));
    }

    @Test
    public void testASourceThatCanNotBeHardenedIsRejected() {
        final Source foreign = new Source() {

            @Override
            public void setSystemId(final String systemId) {
                // not needed
            }

            @Override
            public String getSystemId() {
                return "foreign:a.xsl";
            }
        };

        assertThatThrownBy(() -> new HardeningResourceResolver(request -> foreign, new Configuration()).resolve(request("foreign:a.xsl")))
                .isInstanceOf(XPathException.class).hasMessageContaining("hardened reader");
    }

    @Test
    public void testAHardeningResolverOfTheConfigurationDoesNotRecurse() throws XPathException {
        final Configuration configuration = new Configuration();
        configuration.setResourceResolver(new HardeningResourceResolver(null, configuration));

        assertHardened(
                new HardeningResourceResolver(null, configuration).resolve(request(URI.create(this.folder.toUri() + "a.xsl").toString())));
    }
}
