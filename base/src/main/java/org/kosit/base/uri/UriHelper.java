package org.kosit.base.uri;

import java.net.URI;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Objects;

import org.jspecify.annotations.NonNull;
import org.jspecify.annotations.Nullable;
import org.kosit.base.string.StringHelper;

/**
 * Helper for {@link URI} handling, in particular for URIs that address something inside an archive, as in
 * {@code jar:file:/some.jar!/dir/}.
 * <p>
 * Such URIs are <b>opaque</b>: everything behind the scheme is one scheme specific part and not a hierarchical path. As
 * a consequence {@link URI#resolve(URI)} hands the reference back unchanged instead of resolving it, and
 * {@link URI#normalize()} does nothing at all. The methods of this class unwrap an archive URI to the hierarchical URL
 * it wraps ({@code file:/some.jar!/dir/}) - the path of that URL carries the entry path within the archive - perform
 * the operation there and wrap the result again. For every other URI they behave exactly like their {@link URI}
 * counterparts. {@link #isInside(URI, URI, boolean)} has no such counterpart: it works on the raw form, see there.
 *
 * @author Philip Helger
 */
public final class UriHelper {

    /** Separator between the archive and the entry path within it, as used by {@code jar:} URIs. */
    public static final String ARCHIVE_SEPARATOR = "!/";

    /**
     * @param uri the URI to check. May be <code>null</code>.
     * @return <code>true</code> if the passed URI addresses something inside an archive, meaning it is opaque and its
     *         scheme specific part is the URL of the archive, followed by {@value #ARCHIVE_SEPARATOR} and the entry
     *         path, as in <code>jar:file:/some.jar!/dir/</code>.
     */
    public static boolean isArchiveUri(final @Nullable URI uri) {
        return uri != null && uri.isOpaque() && uri.getRawSchemeSpecificPart().contains(ARCHIVE_SEPARATOR);
    }

    /**
     * Unwraps an archive URI to the hierarchical URL it wraps, so that <code>jar:file:/some.jar!/dir/</code> becomes
     * <code>file:/some.jar!/dir/</code>. Only the outermost wrapper is removed, so an entry within a nested archive
     * like <code>jar:file:/app.jar!/lib/inner.jar!/dir/</code> stays addressable as a whole.
     *
     * @param uri the URI to unwrap. May not be <code>null</code>.
     * @return the hierarchical form of an archive URI, and the passed URI itself for anything else. Never
     *         <code>null</code>.
     */
    public static @NonNull URI getHierarchicalUri(final @NonNull URI uri) {
        Objects.requireNonNull(uri);

        // the raw form is used deliberately: the decoded scheme specific part of e.g. "jar:file:/a%20b.jar!/dir/"
        // would contain a space and could not be parsed again
        return isArchiveUri(uri) ? URI.create(uri.getRawSchemeSpecificPart()) : uri;
    }

    /**
     * Extracts the path of the file that the passed URI addresses, like {@link URI#getPath()} does, but with support
     * for a URI that addresses something inside an archive, where that path is the entry path within the archive and
     * not the location of the archive: the path of <code>jar:file:/some.jar!/dir/a.xsd</code> is
     * <code>/dir/a.xsd</code>. For an entry within a nested archive like
     * <code>jar:file:/app.jar!/lib/inner.jar!/dir/a.xsd</code> the path within the innermost archive is returned,
     * because that is the archive holding the file.
     *
     * @param uri the URI to take the path of. May not be <code>null</code>.
     * @return the decoded path of the addressed file, or <code>null</code> if the passed URI is opaque without
     *         addressing something inside an archive, as in <code>mailto:someone@example.org</code>, exactly like
     *         {@link URI#getPath()} does.
     */
    public static @Nullable String getPath(final @NonNull URI uri) {
        Objects.requireNonNull(uri);

        if (!isArchiveUri(uri)) {
            return uri.getPath();
        }

        // the raw form is searched deliberately: a percent encoded separator within an entry name, as in
        // "jar:file:/some.jar!/dir/a%21%2Fb.xsd", must not be mistaken for the separator itself
        final String rawSchemeSpecificPart = uri.getRawSchemeSpecificPart();
        // the last separator wins: within a nested archive the file is held by the innermost one
        final int separatorIndex = rawSchemeSpecificPart.lastIndexOf(ARCHIVE_SEPARATOR);
        // the separator ends with the slash that starts the entry path, so that slash is kept
        return URI.create(rawSchemeSpecificPart.substring(separatorIndex + 1)).getPath();
    }

    /**
     * Resolves the passed reference against the passed base URI, like {@link URI#resolve(URI)} does, optionally with
     * support for a base URI that addresses something inside an archive.
     *
     * @param base the base URI to resolve against. May not be <code>null</code>.
     * @param reference the reference to resolve. May not be <code>null</code>. An absolute reference is returned
     *            unchanged, exactly like {@link URI#resolve(URI)} does.
     * @param resolveInArchive <code>true</code> to resolve into an archive base URI. Reaching into an archive is opt
     *            in, because it makes the content of a file addressable that is a single opaque resource to everybody
     *            who only looks at the base URI. When it is <code>false</code>, an archive base behaves as it does in
     *            {@link URI#resolve(URI)}: being opaque it can not be resolved against, so the reference is returned
     *            unchanged.
     * @return the resolved URI, in the same form as the base URI, so that a reference resolved against an archive URI
     *         is an archive URI again. Never <code>null</code>.
     */
    public static @NonNull URI resolve(final @NonNull URI base, final @NonNull URI reference, final boolean resolveInArchive) {
        Objects.requireNonNull(base);
        Objects.requireNonNull(reference);

        if (!resolveInArchive || !isArchiveUri(base) || reference.isAbsolute()) {
            // not allowed to reach into the archive, nothing to unwrap, or a reference that replaces the base anyway
            return base.resolve(reference);
        }
        return wrapAsArchiveUri(base.getScheme(), getHierarchicalUri(base).resolve(reference));
    }

    /**
     * Resolves the passed reference against the passed base URI, like {@link URI#resolve(String)} does, optionally with
     * support for a base URI that addresses something inside an archive.
     *
     * @param base the base URI to resolve against. May not be <code>null</code>.
     * @param reference the reference to resolve. May not be <code>null</code>.
     * @param resolveInArchive <code>true</code> to resolve into an archive base URI, see
     *            {@link #resolve(URI, URI, boolean)}.
     * @return the resolved URI, in the same form as the base URI. Never <code>null</code>.
     * @throws IllegalArgumentException if the reference is not a valid URI.
     */
    public static @NonNull URI resolve(final @NonNull URI base, final @NonNull String reference, final boolean resolveInArchive) {
        Objects.requireNonNull(reference);
        return resolve(base, URI.create(reference), resolveInArchive);
    }

    /**
     * Relativizes the passed URI against the passed base URI, like {@link URI#relativize(URI)} does, but with support
     * for an archive URI on either side.
     *
     * @param base the base URI to relativize against. May not be <code>null</code>.
     * @param uri the URI to relativize. May not be <code>null</code>.
     * @return the relative URI, or the passed URI unchanged if it can not be relativized against the base, exactly like
     *         {@link URI#relativize(URI)} does. Never <code>null</code>.
     */
    public static @NonNull URI relativize(final @NonNull URI base, final @NonNull URI uri) {
        Objects.requireNonNull(base);
        Objects.requireNonNull(uri);

        if (!isArchiveUri(base) && !isArchiveUri(uri)) {
            return base.relativize(uri);
        }

        final URI relativized = getHierarchicalUri(base).relativize(getHierarchicalUri(uri));
        // a URI that can not be relativized is returned unchanged, and then it keeps the form it was passed in
        return relativized.isAbsolute() ? uri : relativized;
    }

    /**
     * Normalizes the passed URI, like {@link URI#normalize()} does, but with support for a URI that addresses something
     * inside an archive, where the {@code .} and {@code ..} segments are part of the entry path.
     *
     * @param uri the URI to normalize. May not be <code>null</code>.
     * @return the normalized URI, in the same form as the passed one. Never <code>null</code>.
     */
    public static @NonNull URI normalize(final @NonNull URI uri) {
        Objects.requireNonNull(uri);

        if (!isArchiveUri(uri)) {
            return uri.normalize();
        }
        return wrapAsArchiveUri(uri.getScheme(), getHierarchicalUri(uri).normalize());
    }

    /**
     * Checks whether the passed URI addresses something within the passed base, which is taken as a directory whether
     * or not it ends with a slash, so that a sibling like <code>file:/repo-other/</code> is not within
     * <code>file:/repo</code>.
     * <p>
     * The check works on the path segments: the archive separator {@value #ARCHIVE_SEPARATOR} is located on the raw
     * form, then the path is decoded and split into its segments, the {@code .} and {@code ..} segments are applied,
     * and the result is compared segment by segment with the base. This way percent encoded dot segments like
     * <code>%2e%2e</code> are treated like the plain ones, and an absolute URI containing dot segments, which
     * {@link URI#resolve(URI)} hands back unchanged, is judged by where it really points.
     * </p>
     * <p>
     * The scheme and the authority have to be the same; an empty authority, as in <code>file:///C:/repo/</code>, counts
     * as no authority, as in <code>file:/C:/repo/</code>. A path that starts with two slashes, as the UNC path
     * <code>file:////server/share/</code> does, is never within a base whose path starts with one, and vice versa. An
     * encoded slash, a backslash or a NUL character in the path, or a segment that consists only of dots and spaces
     * without being {@code .} or {@code ..}, makes the URI count as outside, because a file system may read it as more
     * than one segment or as a dot segment. A {@code ..} above the root counts as outside as well.
     * </p>
     * <p>
     * A fragment of the URI is ignored, it is not part of what is opened. A query is allowed unless it contains a dot
     * segment: a <code>file:</code> URL opens path and query as one path, so <code>repo/x?/../../outside.xsl</code>
     * would leave the base. The base itself has neither query nor fragment, otherwise nothing is within it.
     * </p>
     *
     * @param base the base, e.g. the location of a repository. May not be <code>null</code>.
     * @param uri the URI to check. May not be <code>null</code>.
     * @param resolveInArchive <code>true</code> to allow URIs that address something inside an archive, like
     *            <code>jar:file:/some.jar!/repository/</code>. Then base and URI have to be within the same archive,
     *            and the entry paths are compared. With <code>false</code> no archive URI is ever within the base, see
     *            {@link #resolve(URI, URI, boolean)}.
     * @return <code>true</code> if the URI is within the base or is the base itself, <code>false</code> otherwise, also
     *         for a relative or an opaque URI on either side.
     */
    public static boolean isInside(final @NonNull URI base, final @NonNull URI uri, final boolean resolveInArchive) {
        Objects.requireNonNull(base);
        Objects.requireNonNull(uri);

        if (!base.isAbsolute() || !uri.isAbsolute() || hasQueryOrFragment(base) || !isSafeQuery(uri)) {
            return false;
        }
        final boolean archive = isArchiveUri(base);
        if ((archive && !resolveInArchive) || archive != isArchiveUri(uri)) {
            return false;
        }
        return archive ? isInsideArchive(base, uri) : isInsideHierarchical(base, uri);
    }

    private static boolean hasQueryOrFragment(final @NonNull URI uri) {
        return uri.getRawFragment() != null || uri.getRawSchemeSpecificPart().indexOf('?') >= 0;
    }

    /**
     * Checks the query for dot segments, which {@link URI#getRawPath()} does not see. They are rejected and not
     * applied, because {@link #normalize(URI)} leaves them in the URI that is opened.
     */
    private static boolean isSafeQuery(final @NonNull URI uri) {
        final String raw = uri.getRawSchemeSpecificPart();
        final int start = raw.indexOf('?');
        if (start < 0) {
            return true;
        }
        final String query = decode(raw.substring(start));
        if (query == null || query.indexOf('\0') >= 0) {
            return false;
        }
        for (final String segment : query.split("[/\\\\]")) {
            if (segment.length() > 1 && isDotsAndSpaces(segment)) {
                return false;
            }
        }
        return true;
    }

    private static boolean isDotsAndSpaces(final @NonNull String segment) {
        return segment.chars().allMatch(c -> c == '.' || c == ' ');
    }

    private static boolean isInsideArchive(final @NonNull URI base, final @NonNull URI uri) {
        if (!base.getScheme().equalsIgnoreCase(uri.getScheme())) {
            return false;
        }

        // the first separator is the one the JDK splits at: everything before it addresses the archive, everything
        // after it is the entry path. A dot segment must not reach from the entry path into the archive part
        final String rawBase = base.getRawSchemeSpecificPart();
        final String rawUri = uri.getRawSchemeSpecificPart();
        final int baseSeparator = rawBase.indexOf(ARCHIVE_SEPARATOR);
        final int uriSeparator = rawUri.indexOf(ARCHIVE_SEPARATOR);
        final URI baseArchive;
        final URI uriArchive;
        // both separators exist, see isArchiveUri, but the part before one is not necessarily a URI of its own, as
        // in "jar:%41:/some.jar!/dir/"
        try {
            baseArchive = URI.create(rawBase.substring(0, baseSeparator));
            uriArchive = URI.create(rawUri.substring(0, uriSeparator));
        } catch (final IllegalArgumentException e) {
            return false;
        }
        if (uriArchive.getRawQuery() != null) {
            // the base has no query, so this is another archive
            return false;
        }
        // the same archive, not just one in a folder below it
        final List<String> baseArchiveSegments = safeSegments(baseArchive);
        if (baseArchiveSegments == null || !isSameOrigin(baseArchive, uriArchive)
                || !baseArchiveSegments.equals(safeSegments(uriArchive))) {
            return false;
        }
        final List<String> baseEntry = safeSegments(rawBase.substring(baseSeparator + 1));
        final List<String> uriEntry = safeSegments(rawUri.substring(uriSeparator + 1));
        return isPrefix(baseEntry, uriEntry);
    }

    private static boolean isInsideHierarchical(final @NonNull URI base, final @NonNull URI uri) {
        if (!isSameOrigin(base, uri)) {
            return false;
        }
        final List<String> baseSegments = safeSegments(base);
        final List<String> uriSegments = safeSegments(uri);
        return isPrefix(baseSegments, uriSegments);
    }

    /**
     * Checks that two hierarchical URIs have the same scheme and authority, an empty authority counting as none, and
     * that either both or none of their paths start with two slashes: {@link #safeSegments(String)} skips empty
     * segments, so the UNC form <code>file:////server/share/</code> has to be told apart here.
     */
    private static boolean isSameOrigin(final @NonNull URI base, final @NonNull URI uri) {
        return !base.isOpaque() && !uri.isOpaque() && base.getScheme().equalsIgnoreCase(uri.getScheme())
                && Objects.equals(StringHelper.emptyToNull(base.getRawAuthority()), StringHelper.emptyToNull(uri.getRawAuthority()))
                && base.getRawPath() != null && uri.getRawPath() != null
                && base.getRawPath().startsWith("//") == uri.getRawPath().startsWith("//");
    }

    private static @Nullable List<String> safeSegments(final @NonNull URI uri) {
        return uri.getRawPath() == null ? null : safeSegments(uri.getRawPath());
    }

    /**
     * Splits a raw path into its decoded segments, with the dot segments applied.
     *
     * @param rawPath the raw, still percent encoded path
     * @return the segments, or <code>null</code> if the path is not correctly percent encoded, leaves its root or
     *         contains something that is not safe to compare, see {@link #isInside(URI, URI, boolean)}
     */
    private static @Nullable List<String> safeSegments(final @NonNull String rawPath) {
        if (rawPath.toUpperCase(Locale.ROOT).contains("%2F")) {
            // an encoded slash would be a segment containing a slash, which a file system may split
            return null;
        }
        // without an encoded slash every slash of the decoded path is a separator, so the path can be decoded as a
        // whole before splitting it
        final String path = decode(rawPath);
        if (path == null) {
            // may happen if the path is incorrectly percent encoded
            return null;
        }
        if (path.indexOf('\\') >= 0 || path.indexOf('\0') >= 0) {
            // a file system may read a backslash as a separator, and a NUL character may cut off the rest of the path
            return null;
        }
        final List<String> ret = new ArrayList<>();
        // empty segments, also the trailing ones split drops, are skipped like the "." segments
        for (final String segment : path.split("/")) {
            if (segment.isEmpty() || ".".equals(segment)) {
                continue;
            }
            if ("..".equals(segment)) {
                if (ret.isEmpty()) {
                    // the path wants to escape its root, and with that the base directory
                    return null;
                }
                ret.remove(ret.size() - 1);
                continue;
            }
            if (isDotsAndSpaces(segment)) {
                // Windows strips trailing dots and spaces, so "..." or ".. " may end up as a dot segment there
                return null;
            }
            ret.add(segment);
        }
        return ret;
    }

    private static @Nullable String decode(final @NonNull String rawPath) {
        if (rawPath.indexOf('%') < 0) {
            return rawPath;
        }
        try {
            // URLDecoder would turn a '+' into a space, which is not what a URI means by it
            return URLDecoder.decode(rawPath.replace("+", "%2B"), StandardCharsets.UTF_8);
        } catch (final IllegalArgumentException e) {
            return null;
        }
    }

    /**
     * @return <code>true</code> if both are safe, see {@link #safeSegments(String)}, and the segments start with the
     *         prefix
     */
    private static boolean isPrefix(final @Nullable List<String> prefix, final @Nullable List<String> segments) {
        return prefix != null && segments != null && segments.size() >= prefix.size() && segments.subList(0, prefix.size()).equals(prefix);
    }

    /**
     * The inverse of {@link #getHierarchicalUri(URI)}.
     *
     * @param scheme the scheme of the archive URI, e.g. <code>jar</code>.
     * @param hierarchicalUri the URL of the archive including the entry path.
     * @return the archive URI.
     */
    private static @NonNull URI wrapAsArchiveUri(final @NonNull String scheme, final @NonNull URI hierarchicalUri) {
        return URI.create(scheme + ":" + hierarchicalUri.toASCIIString());
    }

    private UriHelper() {
    }

}
