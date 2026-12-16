package tenants

import "slices"

// Pack is a set of features for some kinds of tenant, beyond the shared
// core every tenant has (decision 0048). The values match the Pack enum in
// the API contract.
type Pack string

// The packs.
const (
	// PackPolitical: features for partisan campaigns, such as political
	// contribution receipts and canvassing.
	PackPolitical Pack = "political"
	// PackNonprofit: features for nonprofits, such as memberships and
	// volunteer shifts.
	PackNonprofit Pack = "nonprofit"
	// PackCharityReceipts: official donation receipts under the CRA's
	// rules, which only a registered charity may issue.
	PackCharityReceipts Pack = "charity_receipts"
	// PackBusiness: features for businesses, such as pipelines and
	// invoices.
	PackBusiness Pack = "business"
	// PackPayments: taking payments through the workspace's own Helcim
	// account (decisions 0057 and 0088). Not an office, which must not raise money,
	// and not a campaign until contribution limits and receipts are in
	// (#122).
	PackPayments Pack = "payments"
	// PackPetitions: petitions with a public page to sign (decision
	// 0068). Campaigns, advocacy groups and charities, which may take
	// part in non-partisan public policy dialogue. Not an office: its
	// official petitions go through the legislature, and its own would
	// blur office and campaign work.
	PackPetitions Pack = "petitions"
)

// Packs lists every pack.
var Packs = []Pack{PackPolitical, PackNonprofit, PackCharityReceipts, PackBusiness, PackPayments, PackPetitions}

// kindPacks is the whole pack table: which packs each kind of tenant has.
// Like rolePermissions it is explicit, one line per kind, and a test pins
// it. An office has no pack: what it uses is the shared core, and the
// political pack is for campaigning, which an office must not do.
var kindPacks = map[Kind][]Pack{
	KindOffice:   {},
	KindCampaign: {PackPolitical, PackPetitions},
	KindAdvocacy: {PackNonprofit, PackPayments, PackPetitions},
	KindCharity:  {PackNonprofit, PackCharityReceipts, PackPayments, PackPetitions},
	KindBusiness: {PackBusiness, PackPayments},
}

// Packs returns the kind's packs, in the order of Packs. An unknown kind
// has none.
func (k Kind) Packs() []Pack {
	packs := make([]Pack, 0, len(kindPacks[k]))
	for _, p := range Packs {
		if slices.Contains(kindPacks[k], p) {
			packs = append(packs, p)
		}
	}
	return packs
}

// Has reports whether a tenant of this kind has the pack.
func (k Kind) Has(p Pack) bool {
	return slices.Contains(kindPacks[k], p)
}
