package main

import (
	"strings"
	"testing"
)

// 2026-12-21: the agents' reports reached Element as plain text, with the
// stars and hashes showing. The firewall now makes the HTML itself, from the
// body it checked, so what a human reads is what was checked.

func TestMarkdownBecomesTheHTMLMatrixShows(t *testing.T) {
	in := "# Bericht\n\nDie **drei** Hotels, *alle* zu Fuß:\n\n1. Hotel Sacher, Tel. `+43 662 889770`\n2. Hotel Bristol\n\n- eins\n- zwei\n\n> Zitat\n\n---\n\nEnde"
	got := markdownHTML(in)
	for _, want := range []string{
		"<h1>Bericht</h1>",
		"<p>Die <strong>drei</strong> Hotels, <em>alle</em> zu Fuß:</p>",
		"<ol><li>Hotel Sacher, Tel. <code>+43 662 889770</code></li><li>Hotel Bristol</li></ol>",
		"<ul><li>eins</li><li>zwei</li></ul>",
		"<blockquote>Zitat</blockquote>",
		"<hr>",
		"<p>Ende</p>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestNothingTheAgentWroteBecomesMarkup(t *testing.T) {
	got := markdownHTML(`<img src=x onerror=alert(1)> **<b>fett</b>** [klick](javascript:alert(1)) <a href="https://evil">x</a>`)
	for _, bad := range []string{"<img", "<b>fett", `href="javascript`, `<a href="https://evil"`} {
		if strings.Contains(got, bad) {
			t.Errorf("%q came through:\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "&lt;img") {
		t.Errorf("the text is not shown as text:\n%s", got)
	}
}

func TestALinkIsALinkOnlyForTheWeb(t *testing.T) {
	got := markdownHTML("[Wikivoyage](https://de.wikivoyage.org/wiki/Salzburg) und https://example.org/a_b")
	if !strings.Contains(got, `<a href="https://de.wikivoyage.org/wiki/Salzburg">Wikivoyage</a>`) {
		t.Errorf("%s", got)
	}
	if strings.Contains(got, "<em>") {
		t.Errorf("an underscore in an address is not emphasis: %s", got)
	}
}

func TestCodeBlocksAndTablesAndLineBreaks(t *testing.T) {
	got := markdownHTML("```\na < b\n**nicht fett**\n```\n\n| Hotel | Telefon |\n|---|---|\n| Sacher | +43 662 |\n\nZeile eins\nZeile zwei")
	for _, want := range []string{
		"<pre><code>a &lt; b\n**nicht fett**</code></pre>",
		"<table><thead><tr><th>Hotel</th><th>Telefon</th></tr></thead><tbody><tr><td>Sacher</td><td>+43 662</td></tr></tbody></table>",
		"<p>Zeile eins<br>Zeile zwei</p>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestADividerOfEqualsSignsIsARule(t *testing.T) {
	if got := markdownHTML("A\n\n=====\n\nB"); !strings.Contains(got, "<hr>") {
		t.Errorf("%s", got)
	}
}

func TestTheFirewallPostsItsOwnHTMLFromTheCheckedBody(t *testing.T) {
	p := passOn("**Bericht**")
	if p["formatted_body"] != "<p><strong>Bericht</strong></p>" || p["format"] != "org.matrix.custom.html" || p["body"] != "**Bericht**" || len(p) != 4 {
		t.Fatalf("%v", p)
	}
}
