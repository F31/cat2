// Package cardview holds the single field-projection policy for profile cards.
// The owner, guest, and preview views all read from this registry instead of
// maintaining separate field lists in BFF and profile modules.
package cardview

import (
	"reflect"

	profilecontract "catcube/internal/modules/profile/contract"
)

type Scope int

const (
	Preview Scope = iota
	Guest
	Public
)

type fieldRule struct {
	name           string
	preview        bool
	guest          bool
	public         bool
	visibilityKey  string
	hideForOrg     bool
	clearForPublic bool
}

var cardFields = []fieldRule{
	{name: "UserID", preview: true, guest: true, public: true},
	{name: "SubjectTypeCode", guest: true, public: true},
	{name: "OrgTypeCode", guest: true, public: true},
	{name: "IdentityType", preview: true, guest: true, public: true},
	{name: "Name", preview: true, guest: true, public: true},
	{name: "AvatarFileID", preview: true, guest: true, public: true},
	{name: "RegionCode", guest: true, public: true},
	{name: "IndustryCodes", guest: true, public: true, visibilityKey: "industry"},
	{name: "NeedCodes", guest: true, public: true, visibilityKey: "need"},
	{name: "OfferCodes", guest: true, public: true, visibilityKey: "offer"},
	{name: "AdvantageField", guest: true, public: true, visibilityKey: "advantage_field", hideForOrg: true},
	{name: "Background", guest: true, public: true, visibilityKey: "background", hideForOrg: true},
	{name: "TargetCustomers", guest: true, public: true, visibilityKey: "target_customers", hideForOrg: true},
	{name: "TargetChannels", guest: true, public: true, visibilityKey: "target_channels", hideForOrg: true},
	{name: "CoreStrength", guest: true, public: true, visibilityKey: "core_strength"},
	{name: "OrgHonor", guest: true, public: true},
	{name: "OrgDelivery", guest: true, public: true},
	{name: "Company", guest: true, public: true, clearForPublic: true},
	{name: "JobTitle", guest: true, public: true, clearForPublic: true},
	{name: "Association", guest: true, public: true, clearForPublic: true},
	{name: "IdentityTag", guest: true, public: true, clearForPublic: true},
	{name: "Intro", preview: true, guest: true, public: true, visibilityKey: "intro"},
	{name: "ProfileTier", guest: true, public: true},
	{name: "HasContact", guest: true, public: true},
	{name: "VisibilitySettings", guest: true, public: true},
}

// Project copies only the fields allowed for the requested access scope.
// Public scope also applies the owner's visibility switches and org-only field rules.
func Project(card profilecontract.Card, scope Scope, visibility map[string]bool) profilecontract.Card {
	out := profilecontract.Card{}
	src := reflect.ValueOf(card)
	dst := reflect.ValueOf(&out).Elem()
	for _, rule := range cardFields {
		allowed := (scope == Preview && rule.preview) ||
			(scope == Guest && rule.guest) ||
			(scope == Public && rule.public)
		if !allowed {
			continue
		}
		if scope == Public {
			if rule.clearForPublic || (rule.hideForOrg && card.IdentityType == 2) {
				continue
			}
			if rule.visibilityKey != "" {
				if v, ok := visibility[rule.visibilityKey]; ok && !v {
					continue
				}
			}
		}
		field := src.FieldByName(rule.name)
		if !field.IsValid() {
			panic("cardview: invalid profile card field " + rule.name)
		}
		dst.FieldByName(rule.name).Set(field)
	}
	return out
}
