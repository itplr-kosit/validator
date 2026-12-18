package org.kosit.schematron.resolve;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import org.junit.jupiter.api.Test;

import net.sf.saxon.lib.ResourceRequest;
import net.sf.saxon.trans.XPathException;

/**
 * Tests {@link LocalResourceResolver}: local files only, nothing over the network.
 *
 * @author Andreas Schmitz
 */
public class LocalResourceResolverTest {

    private final LocalResourceResolver resolver = new LocalResourceResolver();

    private static ResourceRequest request(final String uri) {
        final ResourceRequest request = new ResourceRequest();
        request.uri = uri;
        request.relativeUri = uri;
        return request;
    }

    @Test
    public void testLocalFilesAreLeftToTheStandardResolution() throws XPathException {
        for (final String uri : new String[] { "file:/C:/files/a.xml", "file:///tmp/a.xml", "file:/tmp/a%20b.xml",
                "jar:file:/tmp/a.jar!/b.xml" }) {
            assertThat(this.resolver.resolve(request(uri))).as(uri).isNull();
        }
    }

    @Test
    public void testAnythingOnTheNetworkIsRejected() {
        // a host, a UNC path - also percent encoded or with backslashes, which the JDK decodes before it opens the file
        for (final String uri : new String[] { "http://localhost/a.xml", "https://localhost/a.xml", "file://host/share/a.xml",
                "file:////host/share/a.xml", "file:/%2F%2Fhost/share/a.xml", "file:///%5C%5Chost/share/a.xml", "file:/%5Chost/a.xml",
                "jar:http://localhost/a.jar!/b.xml", "jar:file://host/share/a.jar!/b.xml" }) {
            assertThatThrownBy(() -> this.resolver.resolve(request(uri))).as(uri).isInstanceOf(XPathException.class)
                    .hasMessageContaining("is not a local file");
        }
    }
}
