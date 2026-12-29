package main

import "testing"

func ids(nodes []node, links []link) map[string]bool {
	out := map[string]bool{}
	for _, n := range nodes {
		out[n.ID] = true
	}
	for _, l := range links {
		out[l.ID] = true
	}
	return out
}

func TestThePictureShowsTheAgentsToolsThatRun(t *testing.T) {
	units := map[string]string{"torhaus-git.service": "active", "torhaus-packages.service": "active", "torhaus-keystore.service": "active", "torhaus-review.service": "active"}
	got := ids(toolParts(units, true))
	for _, id := range []string{"git", "repositories", "packages", "registries", "keystore", "harness-git", "git-repositories", "harness-packages", "packages-registries", "git-keystore", "edge-keystore", "review", "edge-review", "git-review"} {
		if !got[id] {
			t.Errorf("%s is missing", id)
		}
	}
}

func TestWhatIsSwitchedOffIsNotInThePicture(t *testing.T) {
	if got := ids(toolParts(map[string]string{}, true)); len(got) != 0 {
		t.Errorf("nothing is installed, drawn: %v", got)
	}
	got := ids(toolParts(map[string]string{"torhaus-keystore.service": "active"}, true))
	if !got["keystore"] || got["git-keystore"] || got["git"] {
		t.Errorf("a keystore alone: %v", got)
	}
}
