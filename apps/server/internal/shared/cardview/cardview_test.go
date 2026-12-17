package cardview

import (
	"reflect"
	"testing"

	profilecontract "catcube/internal/modules/profile/contract"
)

// Fields intentionally kept out of all card projections (private/status-only data).
var intentionallyUnexposed = map[string]bool{
	"ContactPhone":          true,
	"RealnameRequired":      true,
	"PendingIdentityType":   true,
	"PendingIdentityStatus": true,
	"PendingIdentityReason": true,
	"PendingNameStatus":     true,
	"PendingName":           true,
}

func TestProjectionCoversEveryProfileCardField(t *testing.T) {
	known := make(map[string]bool, len(cardFields))
	for _, rule := range cardFields {
		if known[rule.name] {
			t.Fatalf("duplicate cardview rule for %s", rule.name)
		}
		known[rule.name] = true
	}
	typ := reflect.TypeOf(profilecontract.Card{})
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		if !known[name] && !intentionallyUnexposed[name] {
			t.Errorf("profile card field %s has no cardview rule; add it to cardFields or intentionallyUnexposed", name)
		}
	}
}

func TestProjectPublicAppliesVisibilityAndPrivacy(t *testing.T) {
	card := profilecontract.Card{
		UserID: 7, IdentityType: 1, Name: "张三", AvatarFileID: 9,
		RegionCode: "110000", IndustryCodes: []string{"I1"}, NeedCodes: []string{"N1"},
		OfferCodes: []string{"O1"}, AdvantageField: "优势领域", Background: "背景",
		TargetCustomers: "客户", TargetChannels: "渠道", CoreStrength: "核心优势",
		OrgHonor: "荣誉", OrgDelivery: "交付", Company: "公司", JobTitle: "职务",
		Association: "协会", IdentityTag: "标签", Intro: "简介", ProfileTier: 2,
		HasContact: true, VisibilitySettings: map[string]bool{"intro": false, "need": false},
	}
	pub := Project(card, Public, card.VisibilitySettings)
	if pub.UserID != 7 || pub.Name != "张三" || pub.CoreStrength != "核心优势" || !pub.HasContact {
		t.Fatalf("public card lost expected fields: %+v", pub)
	}
	if pub.Intro != "" || pub.NeedCodes != nil {
		t.Fatalf("visibility switches did not hide fields: %+v", pub)
	}
	if pub.Company != "" || pub.JobTitle != "" || pub.Association != "" || pub.IdentityTag != "" {
		t.Fatalf("public card leaked cleared private fields: %+v", pub)
	}
	if pub.VisibilitySettings["intro"] {
		t.Fatalf("visibility settings were not preserved: %+v", pub.VisibilitySettings)
	}
}

func TestProjectPublicHidesOrgOnlyFields(t *testing.T) {
	card := profilecontract.Card{
		UserID: 8, IdentityType: 2, Name: "组织",
		AdvantageField: "优势领域", Background: "背景", TargetCustomers: "客户", TargetChannels: "渠道",
		CoreStrength: "核心优势", OrgHonor: "荣誉", OrgDelivery: "交付", VisibilitySettings: map[string]bool{},
	}
	pub := Project(card, Public, card.VisibilitySettings)
	if pub.AdvantageField != "" || pub.Background != "" || pub.TargetCustomers != "" || pub.TargetChannels != "" {
		t.Fatalf("org public card leaked personal fields: %+v", pub)
	}
	if pub.CoreStrength == "" || pub.OrgHonor == "" {
		t.Fatalf("org public card lost public fields: %+v", pub)
	}
}

func TestProjectGuestAndPreviewScopes(t *testing.T) {
	card := profilecontract.Card{
		UserID: 9, IdentityType: 1, Name: "李四", AvatarFileID: 3, Intro: "简介",
		IndustryCodes: []string{"I1"}, ProfileTier: 2, HasContact: true,
		VisibilitySettings: map[string]bool{},
	}
	guest := Project(card, Guest, nil)
	if guest.UserID != 9 || guest.IndustryCodes == nil || !guest.HasContact {
		t.Fatalf("guest card missing public fields: %+v", guest)
	}
	if guest.VisibilitySettings == nil {
		t.Fatalf("guest card should keep visibility settings")
	}
	preview := Project(card, Preview, nil)
	if preview.UserID != 9 || preview.Intro != "简介" {
		t.Fatalf("preview card missing basic fields: %+v", preview)
	}
	if preview.IndustryCodes != nil || !reflect.DeepEqual(preview.VisibilitySettings, map[string]bool(nil)) {
		t.Fatalf("preview card exposed non-preview fields: %+v", preview)
	}
}
