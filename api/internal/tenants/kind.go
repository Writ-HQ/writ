package tenants

import "slices"

// Kind is what kind of organisation a tenant is. The values match the
// CHECK constraint on tenants.kind and the TenantKind enum in the API
// contract.
//
// A tenant's kind is chosen when it is created and never changes: the
// database refuses any change, from every role (migration 00011). Office
// data and campaign data must never mix (docs/decisions/0008), and the
// kind is what tells them apart.
type Kind string

// The five kinds.
const (
	// KindOffice is the constituency office of an elected member, at any
	// level of government.
	KindOffice Kind = "office"
	// KindCampaign is a candidate's campaign, a riding association or
	// another partisan organisation.
	KindCampaign Kind = "campaign"
	// KindAdvocacy is an advocacy group or a nonprofit that is not a
	// registered charity.
	KindAdvocacy Kind = "advocacy"
	// KindCharity is a registered charity, which may issue official
	// donation receipts (decision 0048).
	KindCharity Kind = "charity"
	// KindBusiness is any business.
	KindBusiness Kind = "business"
)

// Kinds lists every kind, in the order the web app offers them.
var Kinds = []Kind{KindOffice, KindCampaign, KindAdvocacy, KindCharity, KindBusiness}

func validKind(kind Kind) error {
	switch {
	case kind == "":
		return &InvalidError{Field: "kind", Required: true, Message: "kind is required."}
	case !slices.Contains(Kinds, kind):
		return &InvalidError{Field: "kind", Message: "kind must be office, campaign, advocacy, charity or business."}
	}
	return nil
}
