package org.kosit.base.xml;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.io.StringReader;
import java.util.ArrayList;
import java.util.List;

import javax.xml.XMLConstants;
import javax.xml.transform.Source;
import javax.xml.transform.dom.DOMSource;
import javax.xml.transform.sax.SAXSource;
import javax.xml.transform.stream.StreamSource;

import org.junit.jupiter.api.Test;
import org.xml.sax.Attributes;
import org.xml.sax.InputSource;
import org.xml.sax.SAXNotSupportedException;
import org.xml.sax.SAXParseException;
import org.xml.sax.helpers.DefaultHandler;
import org.xml.sax.helpers.XMLFilterImpl;

public class HardenedXmlReaderTest {

    private static List<String> parse(final HardenedXmlReader reader, final String xml) throws Exception {
        final List<String> elements = new ArrayList<>();
        reader.setContentHandler(new DefaultHandler() {

            @Override
            public void startElement(final String uri, final String localName, final String qName, final Attributes attributes) {
                elements.add("{" + uri + "}" + localName);
            }
        });
        reader.parse(new InputSource(new StringReader(xml)));
        return elements;
    }

    @Test
    public void aDocumentWithoutDoctypeIsParsedWithNamespaces() throws Exception {
        assertThat(parse(new HardenedXmlReader(), "<a xmlns=\"urn:x\"><b/></a>")).containsExactly("{urn:x}a", "{urn:x}b");
    }

    @Test
    public void aDoctypeIsRejected() {
        assertThatThrownBy(() -> parse(new HardenedXmlReader(), "<!DOCTYPE x [<!ENTITY s SYSTEM \"file:///etc/passwd\">]><x>&s;</x>"))
                .isInstanceOf(SAXParseException.class).hasMessageContaining("DOCTYPE");
        assertThatThrownBy(() -> parse(new HardenedXmlReader(), "<!DOCTYPE x><x/>")).isInstanceOf(SAXParseException.class);
    }

    @Test
    public void theSecurityFeaturesCanNotBeWeakened() throws Exception {
        final HardenedXmlReader reader = new HardenedXmlReader();

        assertThatThrownBy(() -> reader.setFeature(XmlHelper.DISALLOW_DOCTYPE_DECL_FEATURE, false))
                .isInstanceOf(SAXNotSupportedException.class);
        assertThatThrownBy(() -> reader.setFeature(XmlHelper.EXTERNAL_GENERAL_ENTITIES_FEATURE, true))
                .isInstanceOf(SAXNotSupportedException.class);
        assertThatThrownBy(() -> reader.setProperty(XMLConstants.ACCESS_EXTERNAL_DTD, "all")).isInstanceOf(SAXNotSupportedException.class);
        // setting them to what they are is fine, Saxon does so with the features of its configuration
        reader.setFeature(XmlHelper.DISALLOW_DOCTYPE_DECL_FEATURE, true);
        reader.setFeature(XMLConstants.FEATURE_SECURE_PROCESSING, true);
        assertThat(reader.getFeature(XmlHelper.DISALLOW_DOCTYPE_DECL_FEATURE)).isTrue();
        assertThatThrownBy(() -> parse(reader, "<!DOCTYPE x><x/>")).isInstanceOf(SAXParseException.class);
    }

    @Test
    public void theReaderCanNotBeReplacedOrHandedOutAndXIncludeNotSwitchedOn() {
        final HardenedXmlReader reader = new HardenedXmlReader();

        assertThatThrownBy(() -> reader.setParent(new ForeignReader())).isInstanceOf(UnsupportedOperationException.class);
        assertThatThrownBy(reader::getParent).isInstanceOf(UnsupportedOperationException.class);
        assertThatThrownBy(() -> reader.setFeature(XmlHelper.XINCLUDE_FEATURE, true)).isInstanceOf(SAXNotSupportedException.class);
    }

    @Test
    public void aRuleFileIsHandedOverWithAHardenedReader() {
        final Source stream = HardenedXmlReader.harden(new StreamSource(new StringReader("<a/>"), "file:/repo/a.xsl"));
        assertThat(stream).isInstanceOf(SAXSource.class);
        assertThat(((SAXSource) stream).getXMLReader()).isInstanceOf(HardenedXmlReader.class);
        assertThat(stream.getSystemId()).isEqualTo("file:/repo/a.xsl");

        // a reader the source brought is replaced
        final SAXSource sax = new SAXSource(new ForeignReader(), new InputSource("file:/repo/b.xsl"));
        assertThat(((SAXSource) HardenedXmlReader.harden(sax)).getXMLReader()).isInstanceOf(HardenedXmlReader.class);

        // a source that is not parsed stays as it is
        final Source dom = new DOMSource();
        assertThat(HardenedXmlReader.harden(dom)).isSameAs(dom);
    }

    /** Any reader that is not the hardened one. */
    private static final class ForeignReader extends XMLFilterImpl {
    }
}
