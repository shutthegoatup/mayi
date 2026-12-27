// Package mayi answers "may I?" for a person acting on a resource and, when the answer is
// no, gives one reason an app can switch on: the person's permission, the scope of the token
// they lent, the tenant's billing standing, its plan, a quota, or a [Rule] of the app's own.
// It implements the [mayi specification], a profile of the OpenID AuthZEN Authorization API.
//
// An app declares its actions in a [Catalogue] and gives a [Checker] the [Sources] of what
// it knows: who is permitted, what their token holds, each tenant's standing, plan and
// usage. [Checker.Check] answers one check and [Checker.CheckAll] many, asking each source
// once for each tenant.
// [Decide] is the rule underneath, for an app that has the inputs in hand.
//
// Package problem refuses a request with the answer, and package authzen serves a checker
// to clients over the AuthZEN API.
//
// Every zero value is "not known": a zero [Decision] is no answer, never a refusal, and a
// zero input has not been supplied. A request is served only when [Decision.Allowed] is
// true.
//
// [mayi specification]: https://github.com/shutthegoatup/mayi/blob/main/spec/README.md
package mayi
