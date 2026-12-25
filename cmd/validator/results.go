package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/itplr-kosit/validator"
)

// Only retain the summary after writing each report. A report can contain
// the entire source document and embedded attachments.
type row struct {
	schema, schematron, accepted, processed bool
	recommendation, messages                string
}

func summarize(r *validator.Result) row {
	messages := slices.Clone(r.ProcessingErrors)
	for _, e := range r.SchemaErrors {
		messages = append(messages, e.Message)
	}
	if len(r.SchematronResults) > 0 {
		var failed []string
		for _, m := range r.Schematron {
			if m.Failed {
				failed = append(failed, m.Text)
			}
		}
		messages = append(messages, strings.Join(failed, ";"))
	}
	return row{
		schema: r.IsSchemaValid(), schematron: r.IsSchematronValid(),
		accepted: r.IsAcceptable(), processed: r.IsProcessingSuccessful(),
		recommendation: string(r.Recommendation), messages: strings.Join(messages, ";"),
	}
}

func yesNo(b bool) string {
	if b {
		return "Y"
	}
	return "N"
}

func printResults(out io.Writer, rows map[string]row, assertions *assertionSet) int {
	files, messages := 10, 20
	var rejected, errors int
	for file, r := range rows {
		// In the original grid the ANSI color and reset codes also count
		// towards column widths, even when output is redirected.
		files = min(60, max(files, utf8.RuneCountInString(file)+8))
		messages = min(60, max(messages, utf8.RuneCountInString(r.messages)+3))
		if !r.accepted {
			rejected++
		}
		if !r.processed {
			errors++
		}
	}
	rule := strings.Repeat("-", files+messages+32)
	fmt.Fprintf(out, "Results:\n%s\n|%-*s|Schema |Schematron|Acceptance|%-*s|\n", rule, files, "File", messages, "Error/Description")
	for _, file := range slices.Sorted(maps.Keys(rows)) {
		r := rows[file]
		name, desc := []rune(file), []rune(r.messages)
		for line := 0; line < 3 && (len(name) > 0 || len(desc) > 0); line++ {
			section := take(&name, files, line == 0)
			message := take(&desc, messages, line == 2)
			if line == 0 {
				padding := strings.Repeat(" ", max(0, 10-len(r.recommendation))/2)
				fmt.Fprintf(out, "|%-*s|   %s   |    %s     |%-10s|%-*s|\n", files, section,
					yesNo(r.schema), yesNo(r.schematron), padding+r.recommendation, messages, message)
			} else {
				fmt.Fprintf(out, "|%-*s|       |          |          |%-*s|\n", files, section, messages, message)
			}
		}
	}
	fmt.Fprintf(out, "%s\nAcceptable:  %d  Rejected:  %d", rule, len(rows)-rejected, rejected)
	if errors != 0 {
		fmt.Fprintf(out, "  Processing errors:  %d", errors)
	}
	fmt.Fprintln(out)
	if assertions != nil && assertions.run > 0 {
		if assertions.failed > 0 {
			fmt.Fprintf(out, "Assertions run: %d, Assertions failed:  %d\n", assertions.run, assertions.failed)
			return rejected + assertions.failed
		}
		// Successful assertions may explicitly expect an invalid document.
		fmt.Fprintf(out, "Assertions run: %d, Assertions failed: 0\n", assertions.run)
		return 0
	}
	fmt.Fprintln(out)
	return rejected
}

func take(rest *[]rune, width int, dotted bool) string {
	text := *rest
	n := min(len(text), width)
	*rest = text[n:]
	if dotted && n < len(text) {
		return string(text[:n-3]) + "..."
	}
	return string(text[:n])
}
