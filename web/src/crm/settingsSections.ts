// The sections of the CRM's Settings tab, shared by the screen and the
// command palette (which finds them by name without loading the screen).

export type Section = "pipelines" | "fields" | "lists" | "targets" | "mail" | "templates" | "status" | "duplicates" | "trash" | "activity";

export const SECTIONS: { id: Section; label: string }[] = [
  { id: "pipelines", label: "Pipelines" },
  { id: "fields", label: "Fields" },
  { id: "lists", label: "Lists" },
  { id: "targets", label: "Where deals start" },
  { id: "mail", label: "Mail" },
  { id: "templates", label: "Mail templates" },
  { id: "status", label: "Status" },
  { id: "duplicates", label: "Possible duplicates" },
  { id: "trash", label: "Trash" },
  { id: "activity", label: "Activity log" },
];
