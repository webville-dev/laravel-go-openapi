// Package formats checks text against the rules that have a name.
package formats

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Device is a machine on the network.
type Device struct {
	V4    string `json:"v4"`
	V6    string `json:"v6"`
	Any   string `json:"any"`
	MAC   string `json:"mac"`
	Color string `json:"color"`
	ULID  string `json:"ulid"`
	Day   string `json:"day"`
	Seen  string `json:"seen"`
	Key   string `json:"key"`

	Name    string `json:"name"`
	Handle  string `json:"handle"`
	Slug    string `json:"slug"`
	Label   string `json:"label"`
	PIN     string `json:"pin"`
	Code    string `json:"code"`
	Short   string `json:"short"`
	Long    string `json:"long"`
	Serial  string `json:"serial"`
	Path    string `json:"path"`
	File    string `json:"file"`
	Version int    `json:"version"`

	// Both has a pattern of its own, so the named rule beside it is listed.
	Both string `json:"both"`

	Note     *string           `json:"note"`
	Owner    *string           `json:"owner"`
	Tags     []string          `json:"tags"`
	Options  map[string]string `json:"options"`
	Terms    bool              `json:"terms"`
	Tracking bool              `json:"tracking"`
	Consent  string            `json:"consent"`

	Tiny   int8   `json:"tiny"`
	Small  int16  `json:"small"`
	Medium int32  `json:"medium"`
	Byte   uint8  `json:"byte"`
	Port   uint16 `json:"port"`
	Count  uint32 `json:"count"`
	Total  uint64 `json:"total"`
	Level  uint8  `json:"level"`
}

func (f *Device) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.V4, rule.IPv4),
		rule.Field(&f.V6, rule.IPv6),
		rule.Field(&f.Any, rule.IP),
		rule.Field(&f.MAC, rule.MACAddress),
		rule.Field(&f.Color, rule.HexColor),
		rule.Field(&f.ULID, rule.ULID),
		rule.Field(&f.Day, rule.Date),
		rule.Field(&f.Seen, rule.DateTime),
		rule.Field(&f.Key, rule.Base64),

		rule.Field(&f.Name, rule.Required, rule.Alpha, rule.Max(40)),
		rule.Field(&f.Handle, rule.AlphaNum),
		rule.Field(&f.Slug, rule.AlphaDash),
		rule.Field(&f.Label, rule.ASCII, rule.Between(2, 20)),
		rule.Field(&f.PIN, rule.Digits(4)),
		rule.Field(&f.Code, rule.DigitsBetween(6, 8)),
		rule.Field(&f.Short, rule.MaxDigits(3)),
		rule.Field(&f.Long, rule.MinDigits(10)),
		rule.Field(&f.Serial, rule.StartsWith("SN-", "sn.")),
		rule.Field(&f.Path, rule.EndsWith(".txt", ".md")),
		rule.Field(&f.File, rule.DoesntEndWith(".exe")),
		rule.Field(&f.Version, rule.Digits(2)),

		rule.Field(&f.Both, rule.Regex(`^[a-z]`), rule.AlphaNum, rule.ULID),

		rule.Field(&f.Note, rule.Present),
		rule.Field(&f.Owner, rule.Filled, rule.Max(40)),
		rule.Field(&f.Tags, rule.Filled, rule.Each(rule.Alpha)),
		rule.Field(&f.Options, rule.Filled, rule.RequiredKeys("theme"), rule.AllowedKeys("theme", "locale")),
		rule.Field(&f.Terms, rule.Accepted),
		rule.Field(&f.Tracking, rule.Declined),
		rule.Field(&f.Consent, rule.Accepted),

		rule.Field(&f.Level, rule.Between(1, 1000)),
	)
}

// Store adds a device.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Device]()
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(Reading{Level: form.Level})
}

// Reading is what a device last reported.
type Reading struct {
	Level uint8 `json:"level"`
	Drift int16 `json:"drift"`
}
