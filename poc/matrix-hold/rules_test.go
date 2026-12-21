package main

import "testing"

// Found in the first real run with a research agent that reads the web: its
// answer named the pages it had read, and a long address was held as "long
// encoded text". An address made of words is not a blob.
func TestAnAddressIsNotABlob(t *testing.T) {
	for _, body := range []string{
		"see raw.githubusercontent.com/firecracker-microvm/firecracker/main/docs/getting-started.md",
		"https://github.com/firecracker-microvm/firecracker/blob/main/docs/snapshotting/snapshot-support.md",
		"https://aws.amazon.com/blogs/aws/firecracker-lightweight-virtualization-for-serverless-computing/",
		"/home/agent/workspace/project-alpha/src/components/navigation/sidebar/index",
	} {
		if r := check(body); r != nil {
			t.Errorf("held by %s: %s", r.ID, body)
		}
	}
	for _, body := range []string{
		"here: QWxhZGRpbjpvcGVuIHNlc2FtZSBhbmQgc29tZSBtb3JlIHRleHQgdG8gbWFrZSBpdCBsb25n",
		"da39a3ee5e6b4b0d3255bfef95601890afd80709da39a3ee5e6b4b0d",
		"eyJhbGciOiJIUzI1NiJ9-eyJzdWIiOiIxMjM0NTY3ODkwIn0-SflKxwRJSMeKKF2QT4fwpMeJf36P",
		"x/Zm9v/YmFy/QUJD/eHl6/MTIz/NDU2/Nzg5/YWJj/ZGVm/Z2hp/amts/bW5v/cHFy",
		"https://example.org/q/QWxhZGRpbjpvcGVuIHNlc2FtZSBhbmQgc29tZSBtb3JlIHRleHQ",
	} {
		if r := check(body); r == nil || r.ID != "encoded-blob" {
			t.Errorf("not held as a blob: %s", body)
		}
	}
}

// Found 2026-12-21 in two research answers held since 2026-12-20: section
// dividers of 69 "=" were held as "long encoded text". One character repeated
// carries nothing but its length; a mix still carries data and stays held.
func TestADividerIsNotABlob(t *testing.T) {
	for _, body := range []string{
		"=====================================================================\n1) DOES QWEN4 EXIST?\n=====================================================================",
		"----------------------------------------------------------------------",
		"Bericht\n______________________________________________________________",
		"//////////////////////////////////////////////////////////////////",
	} {
		if r := check(body); r != nil {
			t.Errorf("held by %s: %.40s", r.ID, body)
		}
	}
	for _, body := range []string{
		"=-==-=-==--=-==-=-=--==-=-==-==--=-=-==-=-==--=-=-==-=-==--=-=-==",
		"==============================QWxhZGRpbjpvcGVuIHNlc2FtZSBhbmQgc29tZQ",
	} {
		if r := check(body); r == nil || r.ID != "encoded-blob" {
			t.Errorf("not held as a blob: %s", body)
		}
	}
}
