package org.kosit.conformatron.validation;

import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.util.Objects;

import org.conformatron.api.model.validation.CTValidationArtifactReference;
import org.kosit.base.uri.UriHelper;

/**
 * Resolves {@link CTValidationArtifactReference}s against the artifact repository and loads their content
 * (conformatron-api step 5, {@code RETRIEVE_ARTIFACTS}).
 * <p>
 * <b>Security concern</b> (step-05 spec): an artifact reference is untrusted configuration input. Resolution is
 * therefore <b>confined to the repository</b>: the reference is resolved against the repository base URI and the result
 * must stay inside that base. Absolute references pointing elsewhere and relative references escaping the base via
 * {@code ../} are rejected with {@link AccessDeniedException} — they never reach the file system or the network.
 * </p>
 * <p>
 * The repository may live inside an archive ({@code jar:file:/some.jar!/repository/}), which is the case whenever the
 * artifacts are shipped as a jar on the class path. That has to be enabled explicitly, see
 * {@link #ArtifactResolver(URI, boolean)}. It is then handled through {@link UriHelper}, because such URIs are opaque,
 * and the confinement ({@link UriHelper#isInside(URI, URI, boolean)}) requires the same archive and compares the entry
 * paths.
 * </p>
 *
 * @author Andreas Schmitz
 */
public final class ArtifactResolver {

    /** Thrown when a reference resolves outside the configured repository. */
    public static class AccessDeniedException extends Exception {

        public AccessDeniedException(final String message) {
            super(message);
        }
    }

    private final URI repository;

    private final boolean resolveInArchive;

    private static URI normalizeBase(final URI repository) {
        final URI normalized = UriHelper.normalize(repository);
        return normalized.toString().endsWith("/") ? normalized : URI.create(normalized + "/");
    }

    /**
     * Creates a resolver that does not resolve into an archive repository, see {@link #ArtifactResolver(URI, boolean)}.
     *
     * @param repository base URI of the artifact repository; resolution is confined to this location
     */
    public ArtifactResolver(final URI repository) {
        this(repository, false);
    }

    /**
     * @param repository base URI of the artifact repository; resolution is confined to this location
     * @param resolveInArchive {@code true} to resolve references inside a repository that lives in an archive
     *            ({@code jar:file:/some.jar!/repository/}). Off by default: the artifacts of such a repository are the
     *            content of a single file, which an operator granting access to that file does not necessarily intend
     *            to expose entry by entry. With {@code false} every reference into an archive repository is rejected
     *            with an {@link AccessDeniedException}.
     */
    public ArtifactResolver(final URI repository, final boolean resolveInArchive) {
        Objects.requireNonNull(repository);
        if (!repository.isAbsolute()) {
            throw new IllegalArgumentException("repository must be an absolute URI, but was '" + repository.toASCIIString() + "'");
        }
        this.repository = normalizeBase(repository);
        this.resolveInArchive = resolveInArchive;
    }

    /**
     * @return the repository base this resolver is confined to (always ending with {@code /})
     */
    public URI getRepository() {
        return this.repository;
    }

    /**
     * Resolves the reference against the repository without loading it.
     *
     * @param reference the artifact reference
     * @return the absolute URI inside the repository
     * @throws AccessDeniedException if the reference resolves outside the repository
     */
    public URI resolve(final CTValidationArtifactReference reference) throws AccessDeniedException {
        Objects.requireNonNull(reference);

        final URI resolved = UriHelper
                .normalize(UriHelper.resolve(this.repository, reference.getValidationArtifactReference(), this.resolveInArchive));
        if (!UriHelper.isInside(this.repository, resolved, this.resolveInArchive)) {
            throw new AccessDeniedException("Artifact reference '" + reference.getValidationArtifactReference()
                    + "' resolves outside the repository '" + this.repository + "'");
        }
        return resolved;
    }

    /**
     * Resolves the reference and loads the artifact content.
     *
     * @param reference the artifact reference
     * @return the content of the artifact
     * @throws AccessDeniedException if the reference resolves outside the repository
     * @throws IOException if the artifact can not be read (missing or unreadable)
     */
    public byte[] load(final CTValidationArtifactReference reference) throws AccessDeniedException, IOException {
        return read(resolve(reference));
    }

    /**
     * Reads an already-resolved artifact location. Callers must pass a URI obtained from
     * {@link #resolve(CTValidationArtifactReference)} — this method performs no confinement check of its own.
     *
     * @param resolved the resolved artifact location
     * @return the content of the artifact
     * @throws IOException if the artifact can not be read (missing or unreadable)
     */
    public byte[] read(final URI resolved) throws IOException {
        // the stream must be closed: on Windows an open handle to a file: URL keeps the file from being deleted, which
        // is how this surfaced — @TempDir could not clean up after a run
        try ( final InputStream in = resolved.toURL().openStream() ) {
            return in.readAllBytes();
        }
    }
}
