package sales

// MailTemplate is a ready text for a one-to-one email from the CRM (a
// follow-up, materials after a call): a subject and a plain-text body
// with merge fields the composer fills from the deal it is written on.
type MailTemplate struct {
	ID      string `yaml:"id" json:"id"`
	Name    string `yaml:"name" json:"name"`
	Subject string `yaml:"subject,omitempty" json:"subject,omitempty"`
	Body    string `yaml:"body" json:"body"`
	// PipedriveID is the Pipedrive template it was brought from.
	PipedriveID int            `yaml:"pipedrive_id,omitempty" json:"pipedrive_id,omitempty"`
	CreatedBy   string         `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	UpdatedAt   string         `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	Extra       map[string]any `yaml:",inline" json:"-"`
}

// MailTemplateFields are the merge fields a template may use; the composer
// fills them from the deal it is written on.
var MailTemplateFields = []string{"first_name", "name", "company", "deal", "my_name"}
