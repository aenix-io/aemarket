// Settings → Mail templates: the ready emails the composers offer on a
// deal and in Mail, with merge fields filled from the deal; and bringing
// the templates over from Pipedrive once.

import { useEffect, useState } from "react";

import { EmptyState, ErrorState, Icon, Modal, Skeleton, useToast } from "../ui";
import { errorText } from "./useLoad";
import { forgetTemplates, TEMPLATE_FIELDS, templatesApi, type MailTemplate } from "./templates";

export function TemplatesSection() {
  const toast = useToast();
  const [list, setList] = useState<MailTemplate[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<MailTemplate | "new" | null>(null);
  const [busy, setBusy] = useState(false);
  const load = async () => {
    try {
      setList(await templatesApi.list());
      setError(null);
    } catch (e) {
      setError(errorText(e));
    }
    forgetTemplates();
  };
  useEffect(() => {
    void load();
  }, []);
  const bring = async () => {
    setBusy(true);
    try {
      const r = await templatesApi.importPipedrive();
      toast.toast({
        text: r.added ? `${r.added} ${r.added === 1 ? "template" : "templates"} brought from Pipedrive.` : "Every Pipedrive template is here already.",
      });
      await load();
    } catch (e) {
      toast.toast({ tone: "error", text: `The templates were not brought from Pipedrive: ${errorText(e)}` });
    } finally {
      setBusy(false);
    }
  };
  const remove = async (t: MailTemplate) => {
    try {
      await templatesApi.remove(t.id);
      toast.toast({ text: `Template “${t.name}” deleted.` });
      await load();
    } catch (e) {
      toast.toast({ tone: "error", text: `“${t.name}” was not deleted: ${errorText(e)}` });
    }
  };
  if (error && !list) {
    return <ErrorState text={`The templates could not be loaded: ${error}`} onRetry={() => void load()} />;
  }
  if (!list) {
    return <Skeleton shape="row" count={4} columns={2} />;
  }
  return (
    <div className="crm-set-section crm-set-narrow">
      <p className="ui-faint crm-set-lead">
        A template is offered when you write an email on a deal or in Mail. Merge fields are filled from the deal:{" "}
        {TEMPLATE_FIELDS.map((f, i) => (
          <span key={f.key}>
            {i > 0 && ", "}
            <code>{`{{${f.key}}}`}</code> {f.label}
          </span>
        ))}
        . A field left without a value stops the email from going until you replace it.
      </p>
      <div className="crm-set-actions">
        <button type="button" className="ui-btn ui-btn-small ui-btn-primary" onClick={() => setEditing("new")}>
          <Icon name="plus" size={14} /> New template
        </button>
        <button type="button" className="ui-btn ui-btn-small" disabled={busy} onClick={() => void bring()}>
          {busy ? "Bringing…" : "Bring templates from Pipedrive"}
        </button>
      </div>
      {list.length === 0 ? (
        <EmptyState icon="mail" text="There are no templates yet. Write one, or bring yours from Pipedrive." />
      ) : (
        <ul className="crm-tpl-list">
          {list.map((t) => (
            <li key={t.id} className="crm-tpl-row">
              <button type="button" className="ui-link-btn crm-tpl-name" onClick={() => setEditing(t)}>
                {t.name}
              </button>
              <span className="ui-faint ui-ellipsis">{t.subject || t.body.split("\n")[0]}</span>
              {t.pipedrive_id ? <span className="ui-faint">from Pipedrive</span> : <span />}
              <button type="button" className="ui-btn ui-btn-small ui-btn-ghost" aria-label={`Delete ${t.name}`} onClick={() => void remove(t)}>
                <Icon name="trash" size={14} />
              </button>
            </li>
          ))}
        </ul>
      )}
      {editing && (
        <TemplateDialog
          template={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            void load();
          }}
        />
      )}
    </div>
  );
}

function TemplateDialog({ template, onClose, onSaved }: { template: MailTemplate | null; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(template?.name ?? "");
  const [subject, setSubject] = useState(template?.subject ?? "");
  const [body, setBody] = useState(template?.body ?? "Hi {{first_name}},\n\n\n\n{{my_name}}");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    if (!name.trim()) {
      setErr("Give the template a name, such as “Recap after the call”.");
      return;
    }
    if (!body.trim()) {
      setErr("Write the text of the email.");
      return;
    }
    setBusy(true);
    try {
      if (template) {
        await templatesApi.update({ ...template, name, subject, body });
      } else {
        await templatesApi.create({ name, subject, body });
      }
      onSaved();
    } catch (e) {
      setErr(`The template was not saved: ${errorText(e)}`);
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={template ? `Template “${template.name}”` : "New template"}
      width={620}
      footer={
        <>
          <button type="button" className="ui-btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="ui-btn ui-btn-primary" disabled={busy} onClick={() => void save()}>
            Save
          </button>
        </>
      }
    >
      <form
        className="fm-dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="fm-field">
          <span className="fm-label">Name</span>
          <input className="ui-input" data-autofocus value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label className="fm-field">
          <span className="fm-label">Subject</span>
          <input className="ui-input" value={subject} onChange={(e) => setSubject(e.target.value)} placeholder="Recap of our call about {{deal}}" />
        </label>
        <label className="fm-field">
          <span className="fm-label">Text</span>
          <textarea className="ui-input" rows={12} value={body} onChange={(e) => setBody(e.target.value)} />
        </label>
        {err && (
          <p className="ui-field-error" role="alert">
            {err}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Modal>
  );
}
