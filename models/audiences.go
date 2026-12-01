package models

// Fork (audience select, integrations listmonk/AUDIENCE-SELECT-SPEC D1). A campaign's Audience is an
// inclusive subset of its list chosen by criteria, picked beside the List. ONE stored value: the
// campaign attrib `audience`, a string key; absent = the whole list.
//
// The known keys are a registry with ONE home per side, kept in agreement by a db test
// (cmd/audience_db_test.go TestAudienceRegistryAgreement): this Go slice (key + i18n label key, served
// to the page through the server config -- never a JS copy) and the SQL dispatch audience_members
// (schema.sql). The gate campaign_audience_key lists no keys. Adding an audience: one membership
// function, one branch in audience_members, one row here, one i18n label -- nothing else.

// AudienceAttrib is the campaign attribs key holding the audience key.
const AudienceAttrib = "audience"

// LegacyCharityAudienceAttrib is the retired boolean (integrations CHARITY-AUDIENCE-SPEC D2); the API
// refuses it with a message naming `audience`, and migration v6.2.49 converted every stored one.
const LegacyCharityAudienceAttrib = "charity_audience"

// AudienceDef is one registry row: the stored key and its i18n label key.
type AudienceDef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Audiences is the registry (D1). Order is the page's option order after "Whole list".
var Audiences = []AudienceDef{
	{Key: "charity", Label: "campaigns.audience.charity"},
}

// KnownAudience reports whether key is a registry key.
func KnownAudience(key string) bool {
	for _, a := range Audiences {
		if a.Key == key {
			return true
		}
	}
	return false
}

// AudienceKey returns attribs.audience when it is a non-empty string, else "" (the whole list) -- the
// stored value as far as the attribs go. Whether it applies (a regular, non-evergreen broadcast) is
// the SQL gate campaign_audience_key's; the effective served key is the gate's answer.
func (c *Campaign) AudienceKey() string {
	s, _ := c.Attribs[AudienceAttrib].(string)
	return s
}

// ValidAudience (D1) reports whether attribs.audience is absent or a registry key. Any other value
// (an unknown string, the empty string, a non-string) is refused.
func ValidAudience(attribs JSON) bool {
	v, present := attribs[AudienceAttrib]
	if !present {
		return true
	}
	s, ok := v.(string)
	return ok && KnownAudience(s)
}

// HasLegacyCharityAudience reports whether attribs carry the retired key (refused by the API).
func HasLegacyCharityAudience(attribs JSON) bool {
	_, present := attribs[LegacyCharityAudienceAttrib]
	return present
}
