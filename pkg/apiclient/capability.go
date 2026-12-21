package apiclient

import "context"

// This file is the single source of truth for features whose behaviour differs
// between Bitbucket Cloud and Data Center. Bitbucket exposes the same concepts
// through different APIs, and the recurring bug class in this CLI is a Cloud
// branch honouring an input that the DC branch silently drops (or vice versa).
//
// Anything NOT listed here is assumed uniformly supported on both flavors. List
// a capability only when the flavors diverge, then drive the runtime guard, the
// help/docs, and the parity test from this one table so they cannot drift.

// Capability names a flavor-sensitive feature.
type Capability string

const (
	// CapPRRequestChanges: the "request changes" / "needs work" review verdict.
	CapPRRequestChanges Capability = "pr.request-changes"
	// CapPRCloseSourceBranch: deleting the source branch as part of a merge.
	CapPRCloseSourceBranch Capability = "pr.close-source-branch"
	// CapPRCrossForkCreate: opening a PR from a fork into an upstream repo.
	CapPRCrossForkCreate Capability = "pr.cross-fork-create"
	// CapRepoForkImplicitTarget: omitting a fork's destination namespace.
	CapRepoForkImplicitTarget Capability = "repo.fork-implicit-target"
	// CapPRInboxClosedSince: limiting an inbox query by PR close time.
	CapPRInboxClosedSince Capability = "pr.inbox-closed-since"
	// CapPRListUserFilters: repository-scoped PR author/reviewer filters.
	CapPRListUserFilters Capability = "pr.list-user-filters"
	// CapCommentReactions: native emoji reactions on PR comments.
	CapCommentReactions Capability = "comment.reactions"
	// CapMarkdownMentions: user @mentions in PR descriptions and comments.
	CapMarkdownMentions Capability = "markdown.mentions"
)

// SupportLevel describes how a flavor provides a capability.
type SupportLevel string

const (
	// SupportNative: the API does it directly (a single request / native field).
	SupportNative SupportLevel = "native"
	// SupportEmulated: the CLI reproduces the behaviour with extra calls.
	SupportEmulated SupportLevel = "emulated"
	// SupportUnsupported: not available on this flavor yet.
	SupportUnsupported SupportLevel = "unsupported"
)

// Support is a flavor's support for a capability, with a reason for the
// non-native cases (shown in errors / help).
//
// Since and Before declare a version floor inside one flavor: servers at or
// after Since get this support, older ones get Before (unsupported when nil).
// A row without Since applies to every server version and costs no request.
type Support struct {
	Level  SupportLevel `json:"level"`
	Reason string       `json:"reason,omitempty"`
	Since  string       `json:"since,omitempty"`
	Before *Support     `json:"before,omitempty"`
}

// Supported reports whether the capability can be used at all on this flavor.
func (s Support) Supported() bool { return s.Level != SupportUnsupported }

// at resolves the support for one server version. An unknown version counts
// as current, so the request reaches the server and any refusal is its own.
func (s Support) at(v serverVersion) Support {
	if s.Since == "" || !v.known || v.atLeast(parseServerVersion(s.Since)) {
		return s
	}
	if s.Before != nil {
		return *s.Before
	}
	return Support{Level: SupportUnsupported, Reason: "needs server version " + s.Since + " or later"}
}

// capabilitySupport is the divergence table. A flavor missing from a row (or a
// capability missing entirely) defaults to native support.
var capabilitySupport = map[Capability]map[Flavor]Support{
	CapPRRequestChanges: {
		FlavorCloud: {Level: SupportNative},
		FlavorDataCenter: {Level: SupportEmulated,
			Reason: "DC uses a participant-status PUT addressed to the current user; withdrawal requires a confirmed NEEDS_WORK state before setting UNAPPROVED"},
	},
	CapPRCloseSourceBranch: {
		FlavorCloud: {Level: SupportNative},
		FlavorDataCenter: {Level: SupportEmulated,
			Reason: "DC has no native flag; the source branch is deleted with a follow-up call after the merge. Merge-time only — DC cannot pre-set it at PR creation (`pr create --close-source-branch` is rejected there)"},
	},
	CapPRCrossForkCreate: {
		FlavorCloud: {Level: SupportNative},
		FlavorDataCenter: {Level: SupportNative,
			Reason: "DC also requires an explicit --target (the upstream destination branch)"},
	},
	CapRepoForkImplicitTarget: {
		FlavorCloud: {Level: SupportUnsupported,
			Reason: "Bitbucket Cloud requires the destination workspace in every fork request"},
		FlavorDataCenter: {Level: SupportNative},
	},
	CapPRInboxClosedSince: {
		FlavorCloud: {Level: SupportUnsupported,
			Reason: "Bitbucket Cloud exposes no equivalent close-time filter for cross-repository PR listings"},
		FlavorDataCenter: {Level: SupportNative},
	},
	CapPRListUserFilters: {
		FlavorCloud: {Level: SupportNative},
		FlavorDataCenter: {Level: SupportEmulated,
			Reason: "Data Center has no server-side PR author/reviewer filter; pass --updated-since for a bounded recent scan or --all for a full repository scan"},
	},
	CapCommentReactions: {
		FlavorCloud: {Level: SupportUnsupported,
			Reason: "Bitbucket Cloud's REST API has no comment reaction endpoints"},
		FlavorDataCenter: {Level: SupportNative, Since: "7.7",
			Before: &Support{Level: SupportEmulated,
				Reason: "servers before 7.7 have no reactions, only a like; thumbsup is sent as a like and other emoji are rejected"}},
	},
	CapMarkdownMentions: {
		FlavorCloud: {Level: SupportNative,
			Reason: "Cloud REST 2.0 resolves mentions by Atlassian account_id (@{<account_id>}); bare @name and Data Center @\"<username>\" mentions are rejected"},
		FlavorDataCenter: {Level: SupportNative,
			Reason: "Data Center resolves mentions by username and requires double-quoted @\"<username>\" so dotted, hyphenated, or prefix-overlapping names (e.g. @Thomas.Zhuang vs @Thomas) are never split"},
	},
}

// supportFor returns this client's flavor's support for a capability.
func (c *apiClient) supportFor(cap Capability) Support {
	return capabilitySupportFor(cap, c.flavor)
}

// versionedSupport is supportFor resolved against the server version. It reads
// the version (one GET) only for a Data Center row that declares Since, so
// both --dry-run and the live write may call it.
func (c *apiClient) versionedSupport(ctx context.Context, cap Capability) (Support, serverVersion, error) {
	sup := c.supportFor(cap)
	if sup.Since == "" || c.flavor != FlavorDataCenter {
		return sup, serverVersion{}, nil
	}
	v, err := c.dcServerVersion(ctx)
	if err != nil {
		return Support{}, serverVersion{}, err
	}
	return sup.at(v), v, nil
}

func capabilitySupportFor(cap Capability, flavor Flavor) Support {
	if byFlavor, ok := capabilitySupport[cap]; ok {
		if s, ok := byFlavor[flavor]; ok {
			return s
		}
	}
	return Support{Level: SupportNative}
}

// CapabilityMatrix returns a copy of the full divergence table, for rendering in
// help / docs. Keys are stable capability identifiers.
func CapabilityMatrix() map[Capability]map[Flavor]Support {
	out := make(map[Capability]map[Flavor]Support, len(capabilitySupport))
	for cap, byFlavor := range capabilitySupport {
		row := make(map[Flavor]Support, len(byFlavor))
		for f, s := range byFlavor {
			if s.Before != nil {
				before := *s.Before
				s.Before = &before
			}
			row[f] = s
		}
		out[cap] = row
	}
	return out
}
