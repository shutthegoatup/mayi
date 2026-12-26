package authzen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/shutthegoatup/mayi"
)

// check is one evaluation, with its defaults filled in.
type check struct {
	subject  mayi.Subject
	action   string
	resource mayi.Resource
}

type request struct {
	checks []check
	// subjects is every subject the request names, the default among them even when no
	// check uses it.
	subjects []mayi.Subject
	// single means the answer is one decision and not a list of them.
	single bool
}

var errTooMany = errors.New("the request has more evaluations than this server answers at once")

type object = map[string]json.RawMessage

// parse reads a request to the evaluation endpoint, or to the evaluations endpoint if
// batch. Members it does not know are ignored, and a null member is an absent one.
func parse(body []byte, batch bool, maxEvaluations int) (request, error) {
	top, err := whole(body)
	if err != nil {
		return request{}, err
	}
	defaults, err := entitiesIn(top, "")
	if err != nil {
		return request{}, err
	}
	var req request
	if defaults.subject != nil {
		req.subjects = append(req.subjects, *defaults.subject)
	}

	var items []json.RawMessage
	if batch {
		if raw, ok := member(top, "evaluations"); ok {
			if json.Unmarshal(raw, &items) != nil {
				return request{}, errors.New("evaluations must be an array")
			}
		}
		if err := semantic(top); err != nil {
			return request{}, err
		}
	}
	if len(items) == 0 {
		c, err := defaults.complete("the request")
		if err != nil {
			return request{}, err
		}
		req.checks, req.single = []check{c}, true
		return req, nil
	}
	if len(items) > maxEvaluations {
		return request{}, errTooMany
	}

	for i, raw := range items {
		where := fmt.Sprintf("evaluations[%d]", i)
		item, err := objectOf(raw, where)
		if err != nil {
			return request{}, err
		}
		own, err := entitiesIn(item, where+".")
		if err != nil {
			return request{}, err
		}
		if own.subject != nil {
			req.subjects = append(req.subjects, *own.subject)
		}
		c, err := own.over(defaults).complete(where)
		if err != nil {
			return request{}, err
		}
		req.checks = append(req.checks, c)
	}
	return req, nil
}

// whole reads a body that is one JSON object and nothing more.
func whole(body []byte) (object, error) {
	// The decoder would replace what is not UTF-8, and so ask about another id than was sent.
	if !utf8.Valid(body) {
		return nil, errors.New("the request body is not UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return nil, errors.New("the request body is not JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("the request body is more than one JSON value")
	}
	return objectOf(raw, "the request body")
}

// semantic accepts execute_all, the default and the only one this server supports.
func semantic(top object) error {
	raw, ok := member(top, "options")
	if !ok {
		return nil
	}
	options, err := objectOf(raw, "options")
	if err != nil {
		return err
	}
	if _, ok := member(options, "evaluations_semantic"); !ok {
		return nil
	}
	if name, ok := stringMember(options, "evaluations_semantic"); !ok || name != "execute_all" {
		return errors.New("options.evaluations_semantic: this server supports only execute_all")
	}
	return nil
}

// entities are the subject, action and resource of a request or of one evaluation. Each
// is nil where it was not given.
type entities struct {
	subject  *mayi.Subject
	action   *string
	resource *mayi.Resource
}

// entitiesIn reads the entities o gives. One that is given must be whole: AuthZEN has no
// merging of an entity's members with a default's.
func entitiesIn(o object, where string) (entities, error) {
	var e entities
	if raw, ok := member(o, "subject"); ok {
		typ, id, err := typeAndID(raw, where+"subject")
		if err != nil {
			return e, err
		}
		e.subject = &mayi.Subject{Type: typ, ID: id}
	}
	if raw, ok := member(o, "action"); ok {
		action, err := objectOf(raw, where+"action")
		if err != nil {
			return e, err
		}
		name, ok := stringMember(action, "name")
		if !ok {
			return e, errors.New(where + "action.name must be a string")
		}
		if err := optionalObject(action, "properties", where+"action."); err != nil {
			return e, err
		}
		e.action = &name
	}
	if raw, ok := member(o, "resource"); ok {
		typ, id, err := typeAndID(raw, where+"resource")
		if err != nil {
			return e, err
		}
		e.resource = &mayi.Resource{Type: typ, ID: id}
	}
	return e, optionalObject(o, "context", where)
}

func typeAndID(raw json.RawMessage, where string) (typ, id string, err error) {
	o, err := objectOf(raw, where)
	if err != nil {
		return "", "", err
	}
	var ok bool
	if typ, ok = stringMember(o, "type"); !ok {
		return "", "", errors.New(where + ".type must be a string")
	}
	if id, ok = stringMember(o, "id"); !ok {
		return "", "", errors.New(where + ".id must be a string")
	}
	return typ, id, optionalObject(o, "properties", where+".")
}

// over fills in what e does not give from the defaults, each entity whole.
func (e entities) over(defaults entities) entities {
	if e.subject == nil {
		e.subject = defaults.subject
	}
	if e.action == nil {
		e.action = defaults.action
	}
	if e.resource == nil {
		e.resource = defaults.resource
	}
	return e
}

func (e entities) complete(where string) (check, error) {
	switch {
	case e.subject == nil:
		return check{}, errors.New(where + " has no subject")
	case e.action == nil:
		return check{}, errors.New(where + " has no action")
	case e.resource == nil:
		return check{}, errors.New(where + " has no resource")
	}
	return check{*e.subject, *e.action, *e.resource}, nil
}

// member is the member of that name, unless it is absent or null.
func member(o object, name string) (json.RawMessage, bool) {
	raw, ok := o[name]
	return raw, ok && !bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// objectOf reads the members of the object that what names. An object that repeats a
// member name is refused: parsers differ on which of the two they take, and so on who or
// what the request is about.
func objectOf(raw json.RawMessage, what string) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return nil, errors.New(what + " must be an object")
	}
	o := object{}
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return nil, errors.New(what + " must be an object")
		}
		key, _ := name.(string)
		if _, repeated := o[key]; repeated {
			return nil, errors.New(what + " repeats a member name")
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, errors.New(what + " must be an object")
		}
		o[key] = value
	}
	return o, nil
}

// stringMember is the member of that name if it is a string. Only a JSON string
// unmarshals into one, null aside, and member has taken null for absent.
func stringMember(o object, name string) (string, bool) {
	raw, ok := member(o, name)
	if !ok {
		return "", false
	}
	var s string
	return s, json.Unmarshal(raw, &s) == nil
}

func optionalObject(o object, name, where string) error {
	if raw, ok := member(o, name); ok {
		if _, err := objectOf(raw, where+name); err != nil {
			return err
		}
	}
	return nil
}
