package main

// toolParts draws what the agent works with besides its model: the git
// gateway, the package mirror and the password store, each only if this
// installation has it.
func toolParts(units map[string]string, harness bool) ([]node, []link) {
	var nodes []node
	var links []link
	has := func(unit string) bool { return units[unit] != "" }
	if has("torhaus-git.service") {
		nodes = append(nodes,
			node{ID: "git", Unit: "torhaus-git.service", Kind: "door", Zone: "way-out", Label: "Git gateway",
				State:  unitState(units, "torhaus-git.service"),
				Detail: "the agent's only way to repositories: listed ones, checked pushes, no token in the sandbox"},
			node{ID: "repositories", Kind: "outside", Zone: "outside", Label: "Git repositories", State: "unknown",
				Detail: "the repositories listed in the settings"})
		if harness {
			links = append(links, link{ID: "harness-git", From: "harness", To: "git", Kind: "internal", Label: "clone, pull, push"})
		}
		links = append(links, link{ID: "git-repositories", From: "git", To: "repositories", Kind: "plain", Label: "https, with the token from the password store"})
	}
	if has("torhaus-review.service") {
		nodes = append(nodes, node{ID: "review", Unit: "torhaus-review.service", Kind: "page", Zone: "hold", Label: "Review server",
			State: unitState(units, "torhaus-review.service"), Open: "/admin/api/reviews/open",
			Detail: "Forgejo: here a human reads what an agent wants to push, and decides"})
		links = append(links, link{ID: "edge-review", From: "edge", To: "review", Kind: "internal", Label: "its page, for the human"})
		if has("torhaus-git.service") {
			links = append(links, link{ID: "git-review", From: "git", To: "review", Kind: "internal", Label: "shows held pushes, asks for the decision"})
		}
	}
	if has("torhaus-packages.service") {
		nodes = append(nodes,
			node{ID: "packages", Unit: "torhaus-packages.service", Kind: "door", Zone: "way-out", Label: "Package mirror",
				State:  unitState(units, "torhaus-packages.service"),
				Detail: "libraries for the sandbox, read only, as the registries were some days ago"},
			node{ID: "registries", Kind: "outside", Zone: "outside", Label: "Package registries", State: "unknown",
				Detail: "npm, Maven and Gradle, as listed in the settings"})
		if harness {
			links = append(links, link{ID: "harness-packages", From: "harness", To: "packages", Kind: "internal", Label: "asks for libraries"})
		}
		links = append(links, link{ID: "packages-registries", From: "packages", To: "registries", Kind: "plain", Label: "https, download only"})
	}
	if has("torhaus-keystore.service") {
		nodes = append(nodes, node{ID: "keystore", Unit: "torhaus-keystore.service", Kind: "store", Zone: "store", Label: "Password store",
			State: unitState(units, "torhaus-keystore.service"), Open: "/admin/api/keystore/open",
			Detail: "OpenBao: tokens and logins for the outside. Gateways read them, no sandbox can"})
		links = append(links, link{ID: "edge-keystore", From: "edge", To: "keystore", Kind: "mtls", Label: "its page, for the human"})
		if has("torhaus-git.service") {
			links = append(links, link{ID: "git-keystore", From: "git", To: "keystore", Kind: "internal", Label: "reads the repositories' tokens"})
		}
	}
	return nodes, links
}
