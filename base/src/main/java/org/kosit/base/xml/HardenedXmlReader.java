package org.kosit.base.xml;

import java.util.Map;
import java.util.Objects;

import javax.xml.XMLConstants;
import javax.xml.parsers.ParserConfigurationException;
import javax.xml.parsers.SAXParserFactory;
import javax.xml.transform.Source;
import javax.xml.transform.sax.SAXSource;
import javax.xml.transform.stream.StreamSource;

import org.jspecify.annotations.NonNull;
import org.xml.sax.SAXException;
import org.xml.sax.SAXNotRecognizedException;
import org.xml.sax.SAXNotSupportedException;
import org.xml.sax.XMLReader;
import org.xml.sax.helpers.XMLFilterImpl;

/**
 * An {@link XMLReader} that rejects every DOCTYPE and never loads anything external, for rule files - Schematron,
 * included Schematron, XSLT.
 * <p>
 * It is used in two ways. A rule file is handed to Saxon as a {@link SAXSource} with such a reader, see
 * {@link #harden(Source)}, so that the protection does not depend on the processor that parses it. And it is named as
 * the parser class of a Saxon configuration ({@code Feature.SOURCE_PARSER_CLASS} and
 * {@code Feature.STYLE_PARSER_CLASS}), which instantiates it by its name. Each instance is a reader of its own, created
 * from a {@link SAXParserFactory} of its own and hardened before it is handed out. Configuring parser features on a
 * Saxon configuration does not do this reliably: Saxon creates its readers through one static factory per JVM, and the
 * JDK parser applies a feature set on a reader to that factory, so the features only take effect once a hardened
 * configuration has parsed something, and then for every configuration of the JVM.
 * </p>
 * <p>
 * The security features and properties can not be weakened, and the underlying reader can not be replaced; such an
 * attempt is rejected with a {@link SAXNotSupportedException} or an {@link UnsupportedOperationException}.
 * </p>
 *
 * @author Andreas Schmitz
 */
public final class HardenedXmlReader extends XMLFilterImpl {

    /** The security features and the value each one is locked to. */
    private static final Map<String, Boolean> LOCKED_FEATURES = Map.of(XMLConstants.FEATURE_SECURE_PROCESSING, Boolean.TRUE,
            XmlHelper.DISALLOW_DOCTYPE_DECL_FEATURE, Boolean.TRUE, XmlHelper.EXTERNAL_GENERAL_ENTITIES_FEATURE, Boolean.FALSE,
            XmlHelper.EXTERNAL_PARAMETER_ENTITIES_FEATURE, Boolean.FALSE, XmlHelper.LOAD_EXTERNAL_DTD_FEATURE, Boolean.FALSE,
            XmlHelper.XINCLUDE_FEATURE, Boolean.FALSE);

    /** The security properties and the value each one is locked to: no external access at all. */
    private static final Map<String, String> LOCKED_PROPERTIES = Map.of(XMLConstants.ACCESS_EXTERNAL_DTD, "",
            XMLConstants.ACCESS_EXTERNAL_SCHEMA, "");

    /**
     * Creates a new hardened reader.
     *
     * @throws IllegalStateException if the parser of the JDK does not support one of the security features
     */
    public HardenedXmlReader() {
        super();
        try {
            // the parser of the JDK, whatever else is on the class path, because the features are those of the JDK
            final SAXParserFactory factory = SAXParserFactory.newDefaultInstance();
            factory.setNamespaceAware(true);
            factory.setValidating(false);
            factory.setXIncludeAware(false);
            for (final Map.Entry<String, Boolean> feature : LOCKED_FEATURES.entrySet()) {
                factory.setFeature(feature.getKey(), feature.getValue().booleanValue());
            }
            final XMLReader reader = factory.newSAXParser().getXMLReader();
            for (final Map.Entry<String, String> property : LOCKED_PROPERTIES.entrySet()) {
                reader.setProperty(property.getKey(), property.getValue());
            }
            super.setParent(reader);
        } catch (final ParserConfigurationException | SAXException e) {
            throw new IllegalStateException("Can not create a hardened XML reader", e);
        }
    }

    /**
     * Hands a rule file to Saxon with a hardened reader.
     * <p>
     * A {@link StreamSource} becomes a new {@link SAXSource}. A passed {@link SAXSource} is changed in place: the reader
     * it brought, if any, is replaced. Any other kind - a {@link javax.xml.transform.dom.DOMSource}, a
     * {@link javax.xml.transform.stax.StAXSource} - is returned as it is, since it is parsed already or by its own
     * means.
     * </p>
     *
     * @param source the rule file as resolved. May not be <code>null</code>.
     * @return the source to hand to Saxon. Never <code>null</code>.
     */
    public static @NonNull Source harden(final @NonNull Source source) {
        Objects.requireNonNull(source, "source");
        if (source instanceof final SAXSource saxSource) {
            saxSource.setXMLReader(new HardenedXmlReader());
            return saxSource;
        }
        if (source instanceof StreamSource) {
            final SAXSource ret = new SAXSource(new HardenedXmlReader(), SAXSource.sourceToInputSource(source));
            ret.setSystemId(source.getSystemId());
            return ret;
        }
        return source;
    }

    /**
     * The underlying reader is not handed out, since it could be configured around the locks of this one.
     */
    @Override
    public XMLReader getParent() {
        throw new UnsupportedOperationException("The reader of a hardened XML reader is not handed out");
    }

    @Override
    public void setParent(final XMLReader parent) {
        throw new UnsupportedOperationException("The reader of a hardened XML reader can not be replaced");
    }

    @Override
    public void setFeature(final String name, final boolean value) throws SAXNotRecognizedException, SAXNotSupportedException {
        final Boolean locked = LOCKED_FEATURES.get(name);
        if (locked != null) {
            if (locked.booleanValue() != value) {
                throw new SAXNotSupportedException("The feature " + name + " is locked to " + locked);
            }
            return;
        }
        super.setFeature(name, value);
    }

    @Override
    public void setProperty(final String name, final Object value) throws SAXNotRecognizedException, SAXNotSupportedException {
        final String locked = LOCKED_PROPERTIES.get(name);
        if (locked != null) {
            if (!locked.equals(value)) {
                throw new SAXNotSupportedException("The property " + name + " is locked to no access");
            }
            return;
        }
        super.setProperty(name, value);
    }
}
