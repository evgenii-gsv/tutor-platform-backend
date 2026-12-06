package userauth

import (
	"net/mail"
	"strings"
	"unicode/utf8"
)

type Contact struct {
	Email     string
	FirstName string
	LastName  string
}

func (c Contact) Normalize() (Contact, error) {
	c.Email = strings.TrimSpace(strings.ToLower(c.Email))
	c.FirstName = strings.TrimSpace(c.FirstName)
	c.LastName = strings.TrimSpace(c.LastName)
	address, err := mail.ParseAddress(c.Email)
	if err != nil || address.Address != c.Email || len(c.Email) > 254 ||
		!validName(c.FirstName) || !validName(c.LastName) {
		return Contact{}, ErrInvalid
	}
	return c, nil
}

func validName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 100 && !strings.ContainsRune(name, 0)
}
