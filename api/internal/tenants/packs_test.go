package tenants

import (
	"slices"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The whole pack table, written out. Changing which kind has which pack
// means changing this test, on purpose.
func TestPackTable(t *testing.T) {
	want := map[Kind][]Pack{
		KindOffice:   {},
		KindCampaign: {PackPolitical, PackPetitions},
		KindAdvocacy: {PackNonprofit, PackPayments, PackPetitions},
		KindCharity:  {PackNonprofit, PackCharityReceipts, PackPayments, PackPetitions},
		KindBusiness: {PackBusiness, PackPayments},
	}
	if len(kindPacks) != len(want) {
		t.Errorf("the table has %d kinds, want %d", len(kindPacks), len(want))
	}
	for _, kind := range Kinds {
		packs, ok := want[kind]
		if !ok {
			t.Errorf("kind %s is not in this test", kind)
			continue
		}
		if got := kind.Packs(); !slices.Equal(got, packs) {
			t.Errorf("%s.Packs() = %v, want %v", kind, got, packs)
		}
		for _, p := range Packs {
			if got := kind.Has(p); got != slices.Contains(packs, p) {
				t.Errorf("%s.Has(%s) = %v", kind, p, got)
			}
		}
	}
	if Kind("party").Has(PackPolitical) || len(Kind("").Packs()) != 0 {
		t.Error("an unknown kind has a pack")
	}
	if KindCharity.Has("donations") {
		t.Error("an unknown pack was granted")
	}
}

// Office data never reaches a campaign, and an office never campaigns.
func TestOfficeHasNoPoliticalPack(t *testing.T) {
	if KindOffice.Has(PackPolitical) {
		t.Error("an office has the political pack")
	}
	for _, kind := range Kinds {
		if kind != KindCharity && kind.Has(PackCharityReceipts) {
			t.Errorf("%s may issue charity receipts", kind)
		}
	}
}

func TestPacksMatchTheContract(t *testing.T) {
	var got []string
	for _, p := range Packs {
		got = append(got, string(p))
		if !oapi.Pack(p).Valid() {
			t.Errorf("pack %q is not in the Pack enum of the contract", p)
		}
	}
	want := []string{"business", "charity_receipts", "nonprofit", "payments", "petitions", "political"}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("packs = %v, want %v", got, want)
	}
}
