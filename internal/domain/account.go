// Package domain defines account and organization discovery results.
// FEATURE: Account Discovery
package domain

type Account struct {
	Host  string `json:"host"`
	ID    string `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name,omitempty"`
}

type Organization struct {
	Login            string `json:"login"`
	ViaMembership    bool   `json:"viaMembership"`
	ViaRepository    bool   `json:"viaRepository"`
	RepositoryAccess int    `json:"repositoryAccess"`
}

type Repository struct {
	FullName string `json:"fullName"`
	Owner    string `json:"owner"`
	URL      string `json:"url"`
}
