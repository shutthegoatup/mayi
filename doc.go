// Package mayi answers "may I?" for a person acting on a resource and, when the answer is
// no, gives one reason an app can switch on: the person's role, the tenant's billing
// standing, its plan, or a quota. It implements the [mayi specification], a profile of
// the OpenID AuthZEN Authorization API.
//
// An app declares its actions in a [Catalogue] and [Decide] answers a check from what the
// app knows. Package problem refuses a request with the answer.
//
// Every zero value is "not known": a zero [Decision] is no answer, never a refusal, and a
// zero input has not been supplied. A request is served only when [Decision.Allowed] is
// true.
//
// [mayi specification]: https://github.com/shutthegoatup/mayi/blob/main/spec/README.md
package mayi
