// Package stringaction must not compile: an action is a value a catalogue made, never a
// string. The tests build it and expect the compiler to refuse.
package stringaction

import "github.com/shutthegoatup/mayi"

var _, _ = mayi.Decide("members.invite", mayi.Resource{Type: "studio", ID: "st_9"}, mayi.Inputs{})
