package org.kosit.svrl.impl;

import org.jspecify.annotations.Nullable;
import org.oclc.purl.dsdl.svrl.Dir;
import org.oclc.purl.dsdl.svrl.Emph;
import org.oclc.purl.dsdl.svrl.RichText;
import org.oclc.purl.dsdl.svrl.Span;
import org.w3c.dom.Node;

/**
 * Reads the human readable text of an SVRL message ({@code svrl:text}) as plain text.
 *
 * <p>
 * The text is mixed content: strings, the SVRL markup {@code svrl:emph}, {@code svrl:span} and {@code svrl:dir}, and
 * any foreign element. Each contributes its text in document order; the blanks between the pieces belong to the text
 * and are kept, only the text as a whole is trimmed.
 * </p>
 */
public final class SvrlText {

    private SvrlText() {
        // utility class
    }

    /**
     * @param text the text of a failed assertion or successful report, may be {@code null}
     * @return the plain text, trimmed; empty for {@code null}
     */
    public static String plainText(final @Nullable RichText text) {
        if (text == null) {
            return "";
        }
        final StringBuilder builder = new StringBuilder();
        for (final Object o : text.getContent()) {
            builder.append(textOf(o));
        }
        return builder.toString().trim();
    }

    private static String textOf(final @Nullable Object o) {
        if (o instanceof final String s) {
            return s;
        }
        if (o instanceof final Emph emph) {
            return nonNull(emph.getContent());
        }
        if (o instanceof final Span span) {
            return nonNull(span.getContent());
        }
        if (o instanceof final Dir dir) {
            return nonNull(dir.getContent());
        }
        if (o instanceof final Node node) {
            // a foreign element, kept as DOM by the binding
            return nonNull(node.getTextContent());
        }
        return o == null ? "" : o.toString();
    }

    private static String nonNull(final @Nullable String s) {
        return s == null ? "" : s;
    }
}
