package org.kosit.base.uri;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.net.URI;

import org.junit.jupiter.api.Test;

public class UriHelperTest {

    private static final URI JAR_DIR = URI.create("jar:file:/some.jar!/dir/");

    private static final URI FILE_DIR = URI.create("file:/tmp/dir/");

    @Test
    public void isArchiveUri() {
        assertThat(UriHelper.isArchiveUri(null)).isFalse();
        assertThat(UriHelper.isArchiveUri(JAR_DIR)).isTrue();
        assertThat(UriHelper.isArchiveUri(URI.create("jar:file:/some.jar!/dir/a.xsd"))).isTrue();
        // a nested archive, as used for the libraries of an executable jar
        assertThat(UriHelper.isArchiveUri(URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/"))).isTrue();

        assertThat(UriHelper.isArchiveUri(FILE_DIR)).isFalse();
        assertThat(UriHelper.isArchiveUri(URI.create("https://example.org/dir/"))).isFalse();
        assertThat(UriHelper.isArchiveUri(URI.create("dir/a.xsd"))).isFalse();
        // opaque, but not an archive
        assertThat(UriHelper.isArchiveUri(URI.create("mailto:someone@example.org"))).isFalse();
    }

    @Test
    public void getHierarchicalUri() {
        assertThat(UriHelper.getHierarchicalUri(JAR_DIR)).isEqualTo(URI.create("file:/some.jar!/dir/"));
        // only the outermost wrapper is removed, the inner separators stay part of the path
        assertThat(UriHelper.getHierarchicalUri(URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/")))
                .isEqualTo(URI.create("file:/app.jar!/lib/inner.jar!/dir/"));
        // the percent encoding of the archive location is retained
        assertThat(UriHelper.getHierarchicalUri(URI.create("jar:file:/a%20b.jar!/dir/"))).isEqualTo(URI.create("file:/a%20b.jar!/dir/"));

        assertThat(UriHelper.getHierarchicalUri(FILE_DIR)).isEqualTo(FILE_DIR);
        assertThat(UriHelper.getHierarchicalUri(URI.create("mailto:someone@example.org")))
                .isEqualTo(URI.create("mailto:someone@example.org"));
    }

    @Test
    public void getPath() {
        // URI#getPath has nothing to offer for an archive URI, because it is opaque
        assertThat(JAR_DIR.getPath()).isNull();

        assertThat(UriHelper.getPath(JAR_DIR)).isEqualTo("/dir/");
        assertThat(UriHelper.getPath(URI.create("jar:file:/some.jar!/dir/a.xsd"))).isEqualTo("/dir/a.xsd");
        assertThat(UriHelper.getPath(URI.create("jar:file:/some.jar!/"))).isEqualTo("/");
        // an example within the test data jar of the local Maven repository
        assertThat(UriHelper.getPath(URI.create("jar:file:/home/user/.m2/repository/org/kosit/validator-test-data/"
                + "2.0.0-SNAPSHOT/validator-test-data-2.0.0-SNAPSHOT.jar!/examples/simple/input/unknown.xml")))
                        .isEqualTo("/examples/simple/input/unknown.xml");
        // within a nested archive the innermost archive holds the file
        assertThat(UriHelper.getPath(URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/a.xsd"))).isEqualTo("/dir/a.xsd");
        // the percent encoding is resolved, exactly like URI#getPath does
        assertThat(UriHelper.getPath(URI.create("jar:file:/a%20b.jar!/a%20dir/a%20b.xsd"))).isEqualTo("/a dir/a b.xsd");
        // an encoded separator is part of the entry name and not a separator
        assertThat(UriHelper.getPath(URI.create("jar:file:/some.jar!/dir/a%21%2Fb.xsd"))).isEqualTo("/dir/a!/b.xsd");

        assertThat(UriHelper.getPath(FILE_DIR)).isEqualTo("/tmp/dir/");
        assertThat(UriHelper.getPath(URI.create("https://example.org/dir/a%20b.xsd"))).isEqualTo("/dir/a b.xsd");
        assertThat(UriHelper.getPath(URI.create("dir/a.xsd"))).isEqualTo("dir/a.xsd");
        assertThat(UriHelper.getPath(URI.create("mailto:someone@example.org"))).isNull();
    }

    @Test
    public void resolveWithHierarchicalBaseBehavesLikeUriResolve() {
        assertThat(UriHelper.resolve(FILE_DIR, URI.create("a.xsd"), false)).isEqualTo(FILE_DIR.resolve("a.xsd"));
        assertThat(UriHelper.resolve(FILE_DIR, URI.create("sub/a.xsd"), false)).isEqualTo(FILE_DIR.resolve("sub/a.xsd"));
        assertThat(UriHelper.resolve(FILE_DIR, URI.create("../a.xsd"), false)).isEqualTo(FILE_DIR.resolve("../a.xsd"));
        assertThat(UriHelper.resolve(FILE_DIR, URI.create("https://example.org/a.xsd"), false))
                .isEqualTo(URI.create("https://example.org/a.xsd"));
    }

    @Test
    public void resolveDoesNotReachIntoAnArchiveByDefault() {
        // reaching into an archive is opt in, so without it an archive base behaves like it does in URI#resolve:
        // being opaque it can not be resolved against, and the reference is handed back unchanged
        assertThat(JAR_DIR.resolve(URI.create("a.xsd"))).isEqualTo(URI.create("a.xsd"));
        assertThat(UriHelper.resolve(JAR_DIR, URI.create("a.xsd"), false)).isEqualTo(URI.create("a.xsd"));
        assertThat(UriHelper.resolve(JAR_DIR, "a.xsd", false)).isEqualTo(URI.create("a.xsd"));

        // a hierarchical base is not affected by the flag at all
        assertThat(UriHelper.resolve(FILE_DIR, URI.create("a.xsd"), false)).isEqualTo(URI.create("file:/tmp/dir/a.xsd"));
        assertThat(UriHelper.resolve(FILE_DIR, URI.create("a.xsd"), true)).isEqualTo(URI.create("file:/tmp/dir/a.xsd"));
    }

    @Test
    public void resolveWithArchiveBase() {
        assertThat(UriHelper.resolve(JAR_DIR, URI.create("a.xsd"), true)).isEqualTo(URI.create("jar:file:/some.jar!/dir/a.xsd"));
        assertThat(UriHelper.resolve(JAR_DIR, URI.create("sub/a.xsd"), true)).isEqualTo(URI.create("jar:file:/some.jar!/dir/sub/a.xsd"));
        assertThat(UriHelper.resolve(JAR_DIR, URI.create("./a.xsd"), true)).isEqualTo(URI.create("jar:file:/some.jar!/dir/a.xsd"));
        assertThat(UriHelper.resolve(URI.create("jar:file:/some.jar!/dir/sub/"), URI.create("../a.xsd"), true))
                .isEqualTo(URI.create("jar:file:/some.jar!/dir/a.xsd"));
        // the entry path is a path, so it can be left again: first up to the root of the archive, then out of it -
        // it is up to the caller to accept that or not
        assertThat(UriHelper.resolve(JAR_DIR, URI.create("../a.xsd"), true)).isEqualTo(URI.create("jar:file:/some.jar!/a.xsd"));
        assertThat(UriHelper.resolve(JAR_DIR, URI.create("../../a.xsd"), true)).isEqualTo(URI.create("jar:file:/a.xsd"));
        // resolving against an entry, not against a directory
        assertThat(UriHelper.resolve(URI.create("jar:file:/some.jar!/dir/main.xsd"), URI.create("a.xsd"), true))
                .isEqualTo(URI.create("jar:file:/some.jar!/dir/a.xsd"));

        // an absolute reference replaces the base, exactly like URI#resolve does, and is not wrapped
        assertThat(UriHelper.resolve(JAR_DIR, URI.create("file:///etc/passwd"), true)).isEqualTo(URI.create("file:///etc/passwd"));
        assertThat(UriHelper.resolve(JAR_DIR, URI.create("jar:file:/other.jar!/a.xsd"), true))
                .isEqualTo(URI.create("jar:file:/other.jar!/a.xsd"));
    }

    @Test
    public void resolveWithArchiveBaseRetainsPercentEncoding() {
        // the decoded scheme specific part would turn "a%20b.jar" into "a b.jar", which is not a valid URI any more
        assertThat(UriHelper.resolve(URI.create("jar:file:/a%20b.jar!/dir/"), URI.create("a.xsd"), true))
                .isEqualTo(URI.create("jar:file:/a%20b.jar!/dir/a.xsd"));
        assertThat(UriHelper.resolve(URI.create("jar:file:/some.jar!/a%20dir/"), URI.create("a%20b.xsd"), true))
                .isEqualTo(URI.create("jar:file:/some.jar!/a%20dir/a%20b.xsd"));
    }

    @Test
    public void resolveWithNestedArchiveBase() {
        assertThat(UriHelper.resolve(URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/"), URI.create("a.xsd"), true))
                .isEqualTo(URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/a.xsd"));
    }

    @Test
    public void resolveWithStringReference() {
        assertThat(UriHelper.resolve(JAR_DIR, "a.xsd", true)).isEqualTo(URI.create("jar:file:/some.jar!/dir/a.xsd"));
        assertThat(UriHelper.resolve(FILE_DIR, "a.xsd", false)).isEqualTo(URI.create("file:/tmp/dir/a.xsd"));
    }

    @Test
    public void relativize() {
        // this is what the class is about: URI#relativize hands the URI back unchanged if either side is opaque
        assertThat(JAR_DIR.relativize(URI.create("jar:file:/some.jar!/dir/a.xsd"))).isEqualTo(URI.create("jar:file:/some.jar!/dir/a.xsd"));

        assertThat(UriHelper.relativize(JAR_DIR, URI.create("jar:file:/some.jar!/dir/a.xsd"))).isEqualTo(URI.create("a.xsd"));
        assertThat(UriHelper.relativize(JAR_DIR, URI.create("jar:file:/some.jar!/dir/sub/a.xsd"))).isEqualTo(URI.create("sub/a.xsd"));
        // not below the base: the URI is returned unchanged, in the form it was passed in
        assertThat(UriHelper.relativize(JAR_DIR, URI.create("jar:file:/some.jar!/other/a.xsd")))
                .isEqualTo(URI.create("jar:file:/some.jar!/other/a.xsd"));
        assertThat(UriHelper.relativize(JAR_DIR, URI.create("jar:file:/other.jar!/dir/a.xsd")))
                .isEqualTo(URI.create("jar:file:/other.jar!/dir/a.xsd"));
        assertThat(UriHelper.relativize(JAR_DIR, URI.create("file:/tmp/dir/a.xsd"))).isEqualTo(URI.create("file:/tmp/dir/a.xsd"));

        assertThat(UriHelper.relativize(FILE_DIR, URI.create("file:/tmp/dir/a.xsd"))).isEqualTo(URI.create("a.xsd"));
        assertThat(UriHelper.relativize(FILE_DIR, URI.create("file:/tmp/other/a.xsd"))).isEqualTo(URI.create("file:/tmp/other/a.xsd"));
    }

    @Test
    public void normalize() {
        // URI#normalize does nothing on an opaque URI
        assertThat(URI.create("jar:file:/some.jar!/dir/sub/../a.xsd").normalize())
                .isEqualTo(URI.create("jar:file:/some.jar!/dir/sub/../a.xsd"));

        assertThat(UriHelper.normalize(URI.create("jar:file:/some.jar!/dir/sub/../a.xsd")))
                .isEqualTo(URI.create("jar:file:/some.jar!/dir/a.xsd"));
        assertThat(UriHelper.normalize(URI.create("jar:file:/some.jar!/dir/./a.xsd")))
                .isEqualTo(URI.create("jar:file:/some.jar!/dir/a.xsd"));
        assertThat(UriHelper.normalize(JAR_DIR)).isEqualTo(JAR_DIR);

        assertThat(UriHelper.normalize(URI.create("file:/tmp/dir/sub/../a.xsd"))).isEqualTo(URI.create("file:/tmp/dir/a.xsd"));
        assertThat(UriHelper.normalize(URI.create("mailto:someone@example.org"))).isEqualTo(URI.create("mailto:someone@example.org"));
    }

    @Test
    public void isInside() {
        final URI repo = URI.create("file:/path/to/files/repo/");

        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/a.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/sub/a.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/sub/../a.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/./a%20b.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(repo, repo, false)).isTrue();

        // #237: an absolute URI is not normalised by URI#resolve, so its dot segments have to be applied here
        assertThat(UriHelper.isInside(repo, URI.create("file:///path/to/files/repo/../outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/sub/../../outside.xsl"), false)).isFalse();
        // percent encoded dot segments, which URI#normalize does not know
        assertThat(UriHelper.isInside(repo, URI.create("file:///path/to/files/repo/%2e%2e/outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:///path/to/files/repo/%2E%2e/outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:///path/to/files/repo/.%2e/outside.xsl"), false)).isFalse();
        // a segment is decoded once, so a double encoded %252e%252e is the name %2e%2e and stays inside
        assertThat(UriHelper.isInside(repo, URI.create("file:///path/to/files/repo/%252e%252e/a.xsl"), false)).isTrue();
        // a segment that a file system would split or read as a dot segment
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/sub%2F..%2F..%2Foutside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/sub%2f..%2f..%2foutside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/sub%5C..%5C..%5Coutside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/a%00.xsl"), false)).isFalse();
        // an encoded slash counts as outside, even where it would point inside if taken as a separator
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/sub%2Fa.xsl"), false)).isFalse();
        // a double encoded slash is the name a%2Fb
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/a%252Fb.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/sub/..%20/../outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/.../outside.xsl"), false)).isFalse();
        // a query or a fragment does not matter as such
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/a.xsl?v=1"), false)).isTrue();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/a.xsl#x"), false)).isTrue();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/a.xsl#/../../outside.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(URI.create("http://host/repo/"), URI.create("http://host/repo/a.xsl?v=1&u=http://b/"), false))
                .isTrue();
        // but a file: URL opens path and query together, so a dot segment in the query could leave the base
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/x?/../../outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/x?/../a.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/x?/%2e%2e/%2e%2e/outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/x?%2F..%2F..%2Foutside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/x?%5C..%5C..%5Coutside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/x?/..%20/..%20/outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo/a.xsl?%00"), false)).isFalse();
        assertThat(UriHelper.isInside(URI.create("file:/path/to/files/repo/?x"), URI.create("file:/path/to/files/repo/a.xsl"), false))
                .isFalse();
        // a sibling folder whose name starts like the repository
        assertThat(UriHelper.isInside(repo, URI.create("file:/path/to/files/repo-other/a.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(URI.create("file:/path/to/files/repo"), URI.create("file:/path/to/files/repo-other/a.xsl"), false))
                .isFalse();
        assertThat(UriHelper.isInside(URI.create("file:/path/to/files/repo"), URI.create("file:/path/to/files/repo/a.xsl"), false))
                .isTrue();
        // above the root
        assertThat(UriHelper.isInside(URI.create("file:/"), URI.create("file:/../etc/passwd"), false)).isFalse();

        // anything else
        assertThat(UriHelper.isInside(repo, URI.create("http://path/to/files/repo/a.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file://host/path/to/files/repo/a.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("a.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(URI.create("repo/"), URI.create("repo/a.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("mailto:someone@example.org"), false)).isFalse();
    }

    @Test
    public void isInsideWithWindowsStyleFileUris() {
        // URI#resolve drops an empty authority, so file:///C:/ and file:/C:/ are the same place
        final URI repo = URI.create("file:///C:/files/repo/");
        assertThat(UriHelper.isInside(repo, URI.create("file:/C:/files/repo/a.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(repo, repo.resolve("sub/a.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(URI.create("file:/C:/files/repo/"), URI.create("file:///C:/files/repo/a.xsl"), false)).isTrue();

        assertThat(UriHelper.isInside(repo, URI.create("file:///C:/files/repo/../outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/C:/files/repo/../../D:/outside.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(repo, URI.create("file:/D:/files/repo/a.xsl"), false)).isFalse();
        // the comparison is case sensitive, also for the drive letter, which rejects more than Windows would
        assertThat(UriHelper.isInside(repo, URI.create("file:/c:/files/repo/a.xsl"), false)).isFalse();
    }

    @Test
    public void isInsideWithUncFileUris() {
        // File#toURI writes the UNC path \\server\share\repo as file:////server/share/repo/, with an empty authority
        final URI unc = URI.create("file:////server/share/repo/");
        assertThat(UriHelper.isInside(unc, URI.create("file:////server/share/repo/a.xsl"), false)).isTrue();

        // the same segments with one leading slash name a folder on the local drive - and that is what URI#resolve
        // hands back for a UNC base, so it is outside as well
        assertThat(UriHelper.isInside(unc, URI.create("file:/server/share/repo/a.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(unc, unc.resolve("sub/a.xsl"), false)).isFalse();
        assertThat(UriHelper.isInside(URI.create("file:/server/share/repo/"), URI.create("file:////server/share/repo/a.xsl"), false))
                .isFalse();
        assertThat(UriHelper.isInside(unc, URI.create("file:////server/share/repo/../other/a.xsl"), false)).isFalse();

        // Path#toUri, which the CLI uses, writes the server as authority, and with that form URI#resolve keeps it
        final URI withAuthority = URI.create("file://server/share/repo/");
        assertThat(UriHelper.isInside(withAuthority, withAuthority.resolve("sub/a.xsl"), false)).isTrue();
        assertThat(UriHelper.isInside(withAuthority, UriHelper.resolve(withAuthority, "sub/a.xsl", false), false)).isTrue();
        assertThat(UriHelper.isInside(withAuthority, withAuthority.resolve("../other/a.xsl"), false)).isFalse();
    }

    @Test
    public void isInsideAnArchive() {
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/a.xsd"), true)).isTrue();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/sub/../a.xsd"), true)).isTrue();
        assertThat(UriHelper.isInside(JAR_DIR, UriHelper.resolve(JAR_DIR, "sub/a.xsd", true), true)).isTrue();

        // reaching into an archive is opt in, also for an absolute archive URI
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/a.xsd"), false)).isFalse();

        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/../a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/%2e%2e/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/x?/../../a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/a.xsd#x"), true)).isTrue();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/a.xsd?v=1"), true)).isTrue();
        // a query of the archive names another archive
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar?/../other.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir-other/a.xsd"), true)).isFalse();
        // a dot segment of the entry path does not reach into the location of the archive
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/../some.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/other.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/sub/../some.jar!/dir/a.xsd"), true)).isTrue();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("file:/some.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(FILE_DIR, URI.create("jar:file:/tmp/dir/some.jar!/a.xsd"), true)).isFalse();
    }

    @Test
    public void isInsideAnArchiveAppliesTheSameRulesToTheEntryPath() {
        assertThat(UriHelper.isInside(JAR_DIR, JAR_DIR, true)).isTrue();
        assertThat(UriHelper.isInside(URI.create("jar:file:/some.jar!/dir"), URI.create("jar:file:/some.jar!/dir/a.xsd"), true)).isTrue();
        assertThat(UriHelper.isInside(URI.create("jar:file:/some.jar!/dir"), URI.create("jar:file:/some.jar!/dir-other/a.xsd"), true))
                .isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/./a%20b.xsd"), true)).isTrue();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/%252e%252e/a.xsd"), true)).isTrue();

        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/%2E%2e/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/sub/../../a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/sub%2F..%2F..%2Fa.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/sub%5C..%5C..%5Ca.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/a%00.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/sub%2Fa.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/sub/..%20/../a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar!/dir/.../a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(URI.create("jar:file:/some.jar!/"), URI.create("jar:file:/some.jar!/../a.xsd"), true)).isFalse();
    }

    @Test
    public void isInsideAnArchiveRequiresTheSameArchive() {
        // the location of the archive is compared like a hierarchical URI, with its percent encoding resolved
        final URI encoded = URI.create("jar:file:/a%20b.jar!/dir/");
        assertThat(UriHelper.isInside(encoded, URI.create("jar:file:/a%20b.jar!/dir/a.xsd"), true)).isTrue();
        assertThat(UriHelper.isInside(encoded, URI.create("jar:file:/a%20b.jar!/dir/../a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(encoded, URI.create("jar:file:/a%20c.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/some.jar.other!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file:/../some.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:file://host/some.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("zip:file:/some.jar!/dir/a.xsd"), true)).isFalse();
        // the part before the separator is a valid scheme specific part, but no URI of its own
        assertThat(UriHelper.isInside(JAR_DIR, URI.create("jar:%41:/some.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(URI.create("jar:%41:/some.jar!/dir/"), URI.create("jar:%41:/some.jar!/dir/a.xsd"), true)).isFalse();
    }

    @Test
    public void isInsideANestedArchive() {
        // the first separator splits off the archive, the inner archive is part of the entry path
        final URI nested = URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/");
        assertThat(UriHelper.isInside(nested, URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/a.xsd"), true)).isTrue();
        assertThat(UriHelper.isInside(nested, UriHelper.resolve(nested, "sub/a.xsd", true), true)).isTrue();

        assertThat(UriHelper.isInside(nested, URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/../a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(nested, URI.create("jar:file:/app.jar!/lib/inner.jar!/../../a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(nested, URI.create("jar:file:/app.jar!/lib/other.jar!/dir/a.xsd"), true)).isFalse();
        assertThat(UriHelper.isInside(nested, URI.create("jar:file:/app.jar!/lib/inner.jar!/dir/a.xsd"), false)).isFalse();
    }

    @Test
    public void nullParametersAreRejected() {
        assertThatThrownBy(() -> UriHelper.getHierarchicalUri(null)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.getPath(null)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.normalize(null)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.relativize(JAR_DIR, null)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.relativize(null, JAR_DIR)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.resolve(null, URI.create("a.xsd"), false)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.resolve(JAR_DIR, (URI) null, false)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.resolve(JAR_DIR, (String) null, false)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.resolve(null, URI.create("a.xsd"), true)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.resolve(JAR_DIR, (URI) null, true)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.isInside(null, JAR_DIR, true)).isInstanceOf(NullPointerException.class);
        assertThatThrownBy(() -> UriHelper.isInside(JAR_DIR, null, true)).isInstanceOf(NullPointerException.class);
    }
}
