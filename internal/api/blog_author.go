package api

import (
	"encoding/json"
	"strings"
)

// BlogAuthor is an article's author. The API serves a user object, or a
// {"__type":"Reference","id":...} pointer; older responses used a string.
type BlogAuthor struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Firstname string `json:"firstname,omitempty"`
	Lastname  string `json:"lastname,omitempty"`
	Username  string `json:"username,omitempty"`
	Email     string `json:"email,omitempty"`
}

// UnmarshalJSON accepts a user object or a plain string (taken as the name).
func (a *BlogAuthor) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		*a = BlogAuthor{Name: name}
		return nil
	}
	type plain BlogAuthor
	return json.Unmarshal(data, (*plain)(a))
}

// DisplayName returns the most readable identifier available, or "".
func (a *BlogAuthor) DisplayName() string {
	if a == nil {
		return ""
	}
	fullName := strings.TrimSpace(a.Firstname + " " + a.Lastname)
	for _, candidate := range []string{a.Name, fullName, a.Username, a.Email, a.ID} {
		if candidate = strings.TrimSpace(candidate); candidate != "" {
			return candidate
		}
	}
	return ""
}
