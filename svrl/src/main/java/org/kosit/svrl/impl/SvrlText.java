package org.kosit.svrl.impl;

import java.util.Objects;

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
     * Returns the text with all mixed content markup removed.
     *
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
        return switch (o) {
            case null -> "";
            case final String s -> s;
            case final Emph emph -> Objects.requireNonNullElse(emph.getContent(), "");
            case final Span span -> Objects.requireNonNullElse(span.getContent(), "");
            case final Dir dir -> Objects.requireNonNullElse(dir.getContent(), "");
            // a foreign element, kept as DOM by the binding
            case final Node node -> Objects.requireNonNullElse(node.getTextContent(), "");
            default -> o.toString();
        };
    }
}
