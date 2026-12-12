// Package apidoc keeps contracts/openapi.yaml, the description of version 2 of the API, in step
// with the routes the code registers. It has only a test: the document is written by hand, and
// the test fails when a route is added, removed or renamed in the code and not in the document,
// or the other way round. What a route takes and answers is not checked.
package apidoc
