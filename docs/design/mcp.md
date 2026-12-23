# MCP and REST: the same operations, the same rights

Whatever a user can see or do over REST, their Claude can see or do over MCP,
with the rights of that user and under their name. `/mcp` and `/api/` take the
same access token.

## How the tools are made

There are two kinds of tools in `internal/mcptools`:

- **Written by hand** (`tools.go`, `crm.go`, `forms.go` and the rest). They
  gather several reads into one answer for an agent, or word a job for it, and
  call the service directly.
- **Made of REST operations** (`rest_*.go`). Each is a row of a table: the
  route, which arguments go into its path, query and body, and what the tool
  says about it. The call is served in process by the REST handler itself, as
  the caller, through the same guard as a request from outside. The role
  check, the validation, the service method and the audit entry are therefore
  the ones of REST.

A tool covers one entity or one job. When it has several operations, `action`,
`kind`, `what` or `section` picks one, and the description lists what each
needs.

Three things differ from the route behind a tool:

- `crm_form_save` (update) and `crm_settings_save` (settings, lists) read the
  record first and lay the given fields over it, because their routes replace
  the whole record.
- An operation that sends or publishes something outside, deletes something the
  Trash does not keep, merges records or replaces the access policy runs only
  with `confirmed: true`, which Claude sets after the user read what
  will happen and agreed.
- `sales_sequence_enrol` refuses a call without `company_ids` unless
  `filter: true` says that the filters choose the companies.

Every tool carries the MCP hints: `readOnlyHint` when it only reads,
`destructiveHint` when it deletes, replaces or sends, `openWorldHint` when it
reaches outside aemarket (mail, publishing, Pipedrive, the enrichers).

No tool returns a token, a password or a session key. An account or a mailbox
is connected in the browser: `crm_mailbox_connect` and
`content_account_connect` return the address of the sign-in page. The second also
takes a token or an app password for the destinations that have no sign-in; the
value passes through the conversation and is never returned.

## The tools made of REST operations

| Area | Read | Change | Delete, send or publish |
| --- | --- | --- | --- |
| Workspace | `crm_whoami`, `crm_config`, `crm_access`, `crm_audit_log`, `crm_ops_status`, `crm_notifications`, `crm_trash`, `crm_directory`, `sales_state`, `assistant_dashboard_data` | `crm_settings_save`, `sales_settings_save`, `crm_notifications_seen`, `crm_undo`, `assistant_space_update` | `crm_access_policy_save` |
| Forms | `crm_form_preview`, `crm_submission_undo_preview`, `crm_receipts` | `crm_form_save`, `crm_import_proposals`, `crm_receipts_mark` | `crm_form_delete`, `crm_receipts_send` |
| Conferences | `crm_conferences` | `crm_conference_save` | `crm_conference_delete` |
| CRM | `crm_companies`, `crm_people`, `crm_search`, `crm_tasks`, `crm_deal_record`, `crm_views`, `crm_file` | `crm_pipeline_save`, `crm_field_save`, `crm_set_fields`, `crm_bulk_edit`, `crm_create_deal_from_person`, `crm_update_activity`, `crm_update_note`, `crm_file_upload`, `crm_dismiss_duplicates`, `crm_person_export`, `crm_import_pipedrive` | `crm_delete`, `crm_pipeline_delete`, `crm_views_save`, `crm_merge`, `crm_person_erase` |
| Mail | `crm_mailboxes`, `crm_mail_threads`, `crm_mail_pending`, `crm_mail_templates` | `crm_mailbox_connect`, `crm_mailbox_update`, `crm_mail_sync`, `crm_mail_link`, `crm_mail_cancel`, `crm_mail_template_save` | `crm_mailbox_remove` |
| Campaigns | `crm_campaign_info`, `crm_sending` | `crm_campaign_save`, `crm_campaign_cancel`, `crm_sender_save`, `crm_suppress` | `crm_campaign_send`, `crm_unsuppress`, `crm_sending_resume` |
| Outreach | `sales_history`, `sales_attribution`, `sales_playbook` | `sales_create`, `sales_company_pass`, `sales_update_signal`, `sales_import_csv`, `sales_update_content`, `sales_feedback_save`, `sales_playbook_save`, `sales_template_save`, `sales_sequence_start`, `sales_sequence_enrol`, `sales_draft_save` | `sales_delete`, `sales_draft_approve`, `sales_sequences_run`, `sales_pipedrive_push` |
| Content | `content_history`, `content_task`, `content_image`, `content_variant_info`, `content_videos`, `content_media`, `content_channels` | `content_article_save`, `content_publication_set`, `content_task_manage`, `content_image_save`, `content_variants_create`, `content_variant_move`, `content_video_publish`, `content_upload`, `content_account_connect`, `content_account_update` | `content_variant_publish`, `content_delete` |

## Adding a route

`TestMCPParity` (`internal/server/mcp_parity_test.go`) lists the routes the
server registers and fails when one has neither a tool nor an entry in
`noTool`, the list of exemptions with their reasons (OAuth callbacks, static
files, webhooks, the pages recipients and visitors open, flows that exist only
in a browser). Add an operation to a tool in `rest_*.go`, or a reason to
`noTool`. `TestMCPRolesFollowREST` and `TestMCPArgumentsReachREST` then call
the new operation as every role and with every argument by themselves.

A route that ends in `{action}` lists its actions in `api.ActionRoutes`.

## REST with an access token

A script calls `/api/` with `Authorization: Bearer <token>`. The token is the
one `/mcp` takes: aemarket's own OAuth server issues it, it belongs to the user
who signed in, and it lives 14 days. The rights are worked out from the access
policy on every request, so a role taken away is gone at once.

- The metadata at `/.well-known/oauth-authorization-server` names the
  endpoints: register a client (`POST /oauth/register` with a loopback
  `redirect_uris`), send the user to `/oauth/authorize` with a PKCE S256
  challenge, and trade the code at `/oauth/token`.
- A request with a token needs no `Origin`. The session cookie works as before
  and still needs the same origin for every write.
- A token that is unknown, expired or issued by another server is refused with
  401 and a `WWW-Authenticate` header that names the metadata, even when a
  valid cookie comes with it. A browser session's id is not a token.
- The token opens the API, not the pages.

```sh
curl -H "Authorization: Bearer $TOKEN" https://market.example.com/api/crm/forms
```
