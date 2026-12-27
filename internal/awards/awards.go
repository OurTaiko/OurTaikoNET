// Package awards is what is said between the 段位 courses (package dans) and the part that keeps
// players' badges: an attempt, and that it will never be taken. The titles and other items passing
// a course gives are given by rule (package rewards/rules).
package awards

import "fmt"

// Request is one 段位 attempt as Profile records it.
type Request struct {
	Key         string `json:"key"`
	UserID      string `json:"userId"`
	CourseID    string `json:"courseId"`
	CourseTitle string `json:"courseTitle"`
	Official    bool   `json:"official"`
	Verdict     int    `json:"verdict"`
	Dan         *int   `json:"dan"`
}

// Rejection is Profile turning an award down for good because the request itself is
// wrong, unlike Profile being unreachable or failing for a while: asking again cannot help.
type Rejection struct {
	Status int
	Code   string
	// Message is for people; the code is what programs go by.
	Message string
}

func (e *Rejection) Error() string {
	return fmt.Sprintf("the award was rejected: HTTP %d %s", e.Status, e.Code)
}
