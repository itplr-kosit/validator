package org.kosit.schematron.resolve;

import java.io.InputStream;
import java.io.Reader;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.w3c.dom.ls.LSInput;

/**
 * Immutable {@link LSInput} that provides a byte stream, for the resolvers of this package. There is no other source
 * and no encoding, so the parser detects the encoding from the stream.
 *
 * @author Andreas Penski
 */
final class LSInputImpl implements LSInput {

    private final @Nullable String publicId;

    private final @Nullable String systemId;

    private final @Nullable String baseURI;

    private final InputStream byteStream;

    /**
     * Instantiates a new instance.
     *
     * @param publicId the publicId
     * @param systemId the systemId
     * @param baseURI the baseURI
     * @param byteStream the content, closed by the parser
     */
    LSInputImpl(final @Nullable String publicId, final @Nullable String systemId, final @Nullable String baseURI,
            final @NonNull InputStream byteStream) {
        this.publicId = publicId;
        this.systemId = systemId;
        this.baseURI = baseURI;
        this.byteStream = byteStream;
    }

    @Override
    public InputStream getByteStream() {
        return this.byteStream;
    }

    @Override
    public @Nullable String getSystemId() {
        return this.systemId;
    }

    @Override
    public @Nullable String getPublicId() {
        return this.publicId;
    }

    @Override
    public @Nullable String getBaseURI() {
        return this.baseURI;
    }

    @Override
    public @Nullable Reader getCharacterStream() {
        return null;
    }

    @Override
    public @Nullable String getStringData() {
        return null;
    }

    @Override
    public @Nullable String getEncoding() {
        return null;
    }

    @Override
    public boolean getCertifiedText() {
        return false;
    }

    @Override
    public void setByteStream(final InputStream byteStream) {
        throw readOnly();
    }

    @Override
    public void setSystemId(final String systemId) {
        throw readOnly();
    }

    @Override
    public void setPublicId(final String publicId) {
        throw readOnly();
    }

    @Override
    public void setBaseURI(final String baseURI) {
        throw readOnly();
    }

    @Override
    public void setCharacterStream(final Reader characterStream) {
        throw readOnly();
    }

    @Override
    public void setStringData(final String stringData) {
        throw readOnly();
    }

    @Override
    public void setEncoding(final String encoding) {
        throw readOnly();
    }

    @Override
    public void setCertifiedText(final boolean certifiedText) {
        throw readOnly();
    }

    private static UnsupportedOperationException readOnly() {
        return new UnsupportedOperationException("This input is read-only");
    }
}
