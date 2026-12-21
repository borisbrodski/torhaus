package main

import (
	"fmt"
	"html"
	"regexp"
	"strings"
)

// markdownHTML turns the Markdown an agent wrote into the HTML that Matrix
// clients show (formatted_body). Everything is escaped first; only then do
// the few marks below become tags, so nothing the agent wrote can become
// markup of its own. Links are links only to http and https. Decided
// 2026-12-21: the reports reached Element with their stars and hashes.
func markdownHTML(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out strings.Builder
	var para []string
	flush := func() {
		if len(para) > 0 {
			out.WriteString("<p>" + strings.Join(para, "<br>") + "</p>")
			para = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		switch {
		case t == "":
			flush()
		case strings.HasPrefix(t, "```"):
			flush()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, html.EscapeString(lines[i]))
			}
			out.WriteString("<pre><code>" + strings.Join(code, "\n") + "</code></pre>")
		case mdRule.MatchString(t):
			flush()
			out.WriteString("<hr>")
		case mdHeading.MatchString(t):
			flush()
			m := mdHeading.FindStringSubmatch(t)
			n := len(m[1])
			out.WriteString(fmt.Sprintf("<h%d>%s</h%d>", n, inline(m[2]), n))
		case mdBullet.MatchString(l) || mdNumber.MatchString(l):
			flush()
			re, tag := mdBullet, "ul"
			if mdNumber.MatchString(l) {
				re, tag = mdNumber, "ol"
			}
			out.WriteString("<" + tag + ">")
			for ; i < len(lines) && re.MatchString(lines[i]); i++ {
				out.WriteString("<li>" + inline(re.FindStringSubmatch(lines[i])[1]) + "</li>")
			}
			i--
			out.WriteString("</" + tag + ">")
		case strings.HasPrefix(t, ">"):
			flush()
			var q []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				q = append(q, inline(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">"))))
			}
			i--
			out.WriteString("<blockquote>" + strings.Join(q, "<br>") + "</blockquote>")
		case strings.Contains(t, "|") && i+1 < len(lines) && mdTableLine.MatchString(strings.TrimSpace(lines[i+1])):
			flush()
			out.WriteString("<table><thead><tr>")
			for _, c := range cells(t) {
				out.WriteString("<th>" + inline(c) + "</th>")
			}
			out.WriteString("</tr></thead><tbody>")
			for i += 2; i < len(lines) && strings.Contains(lines[i], "|") && strings.TrimSpace(lines[i]) != ""; i++ {
				out.WriteString("<tr>")
				for _, c := range cells(strings.TrimSpace(lines[i])) {
					out.WriteString("<td>" + inline(c) + "</td>")
				}
				out.WriteString("</tr>")
			}
			i--
			out.WriteString("</tbody></table>")
		default:
			para = append(para, inline(t))
		}
	}
	flush()
	return out.String()
}

var (
	mdHeading   = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*$`)
	mdRule      = regexp.MustCompile(`^(-{3,}|\*{3,}|_{3,}|={3,})$`)
	mdBullet    = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	mdNumber    = regexp.MustCompile(`^\s*\d{1,3}[.)]\s+(.*)$`)
	mdTableLine = regexp.MustCompile(`^\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?$`)
	mdCode      = regexp.MustCompile("`([^`]+)`")
	mdLink      = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^\s)]+)\)`)
	mdBareURL   = regexp.MustCompile(`https?://[^\s<]+`)
	mdStrong    = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	mdEm        = regexp.MustCompile(`(^|[^*\w])\*([^*\s][^*]*)\*`)
)

func cells(row string) []string {
	row = strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|")
	parts := strings.Split(row, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// inline escapes one line and then marks code, links, bold and italics. Code
// and addresses are set aside first, so that a star or an underscore in them
// stays what it is.
func inline(s string) string {
	var kept []string
	keep := func(h string) string {
		kept = append(kept, h)
		return fmt.Sprintf("\x00%d\x00", len(kept)-1)
	}
	s = mdCode.ReplaceAllStringFunc(s, func(m string) string {
		return keep("<code>" + html.EscapeString(mdCode.FindStringSubmatch(m)[1]) + "</code>")
	})
	s = mdLink.ReplaceAllStringFunc(s, func(m string) string {
		p := mdLink.FindStringSubmatch(m)
		return keep(`<a href="` + html.EscapeString(p[2]) + `">` + html.EscapeString(p[1]) + "</a>")
	})
	s = mdBareURL.ReplaceAllStringFunc(s, func(m string) string { return keep(html.EscapeString(m)) })
	s = html.EscapeString(s)
	s = mdStrong.ReplaceAllString(s, "<strong>$1</strong>")
	s = mdEm.ReplaceAllString(s, "$1<em>$2</em>")
	for i, k := range kept {
		s = strings.Replace(s, fmt.Sprintf("\x00%d\x00", i), k, 1)
	}
	return s
}

// passOn is what the firewall posts for an agent: the body it checked, and the
// HTML made from that body here. Anything else the agent sent, its own HTML
// included, stays behind: what a human reads is what was checked.
func passOn(body string) map[string]any {
	return map[string]any{"msgtype": "m.text", "body": body, "format": "org.matrix.custom.html", "formatted_body": markdownHTML(body)}
}
