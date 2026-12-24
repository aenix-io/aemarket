package mcptools

// The client and partner portals. Whatever changes what a guest sees is a
// person's decision in the browser, so the tools made of REST routes only
// read; closing an access is a tool of internal/portal, and an invitation or
// an extension is proposed through the assistant.
var restPortalTools = []restTool{
	{
		Name: "crm_portal_spaces", Hints: reads,
		Doc:  "The client and partner portals: how each is connected (state stopped waits for an administrator's decision, unavailable means guests cannot enter), and every space, which is what the company shares with one organization: its contact, its phase, and its members with their state (invited, active, expired, revoked) and the end of their access.",
		Args: struct{}{},
		Ops:  []op{{Route: "GET /portal/spaces"}},
	},
	{
		Name: "crm_portal_space", Hints: reads,
		Doc: "The portals of one company: its spaces with their members, and the people who can be invited with the warnings about their addresses (free_mail: a public mail provider; other_domain: not the company's domain). card_email is set when the person's card has another address than the one they sign in with. Propose an invitation with assistant_propose_portal_invite, an extension with assistant_propose_portal_extend; close an access with crm_portal_revoke.",
		Args: struct {
			CompanyID string `json:"company_id"`
		}{},
		Ops: []op{{Route: "GET /portal/companies/{company_id}"}},
	},
}
