package org.kosit.schematron.resolve;

import java.io.InputStream;
import java.io.Reader;

import org.w3c.dom.ls.LSInput;

/**
 * Simple {@link LSInput} implementation that can provide a stream, for the resolvers of this package.
 *
 * @author Andreas Penski
 */
final class LSInputImpl implements LSInput {

    private Reader characterStream;

    private InputStream byteStream;

    private String systemId;

    private String publicId;

    private String baseURI;

    private String encoding;

    private boolean certifiedText;

    private String stringData;

    /**
     * Instantiates a new instance.
     *
     * @param publicId the publicId
     * @param systemId the systemId
     * @param baseURI the baseURI
     */
    LSInputImpl(final String publicId, final String systemId, final String baseURI) {
        this.publicId = publicId;
        this.systemId = systemId;
        this.baseURI = baseURI;
    }

    @Override
    public boolean getCertifiedText() {
        return this.certifiedText;
    }

    @Override
    public Reader getCharacterStream() {
        return this.characterStream;
    }

    @Override
    public InputStream getByteStream() {
        return this.byteStream;
    }

    @Override
    public String getSystemId() {
        return this.systemId;
    }

    @Override
    public String getPublicId() {
        return this.publicId;
    }

    @Override
    public String getBaseURI() {
        return this.baseURI;
    }

    @Override
    public String getEncoding() {
        return this.encoding;
    }

    @Override
    public String getStringData() {
        return this.stringData;
    }

    @Override
    public void setCharacterStream(final Reader characterStream) {
        this.characterStream = characterStream;
    }

    @Override
    public void setByteStream(final InputStream byteStream) {
        this.byteStream = byteStream;
    }

    @Override
    public void setSystemId(final String systemId) {
        this.systemId = systemId;
    }

    @Override
    public void setPublicId(final String publicId) {
        this.publicId = publicId;
    }

    @Override
    public void setBaseURI(final String baseURI) {
        this.baseURI = baseURI;
    }

    @Override
    public void setEncoding(final String encoding) {
        this.encoding = encoding;
    }

    @Override
    public void setCertifiedText(final boolean certifiedText) {
        this.certifiedText = certifiedText;
    }

    @Override
    public void setStringData(final String stringData) {
        this.stringData = stringData;
    }
}
