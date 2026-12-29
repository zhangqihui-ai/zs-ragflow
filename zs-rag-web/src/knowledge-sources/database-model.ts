import { databasesPath } from "../library-routes";
export const engines = ["mysql", "postgresql"];
export const tabs = ["数据表", "结构与数据", "同步日志"];
export type Scope = "all" | "selected" | "except";
export type Field = {
  name: string;
  label: string;
  type: string;
  comment: string;
  note: string;
  nullable: boolean;
  pk: boolean;
  enabled: boolean;
  preview: "show" | "mask" | "hide";
  missing?: boolean;
};
export type Table = {
  name: string;
  label: string;
  comment: string;
  note: string;
  rows: number | null;
  fields: Field[];
  missing?: boolean;
};
export type Relation = {
  from: string;
  field: string;
  to: string;
  ref: string;
  kind: string;
  note: string;
  physical?: boolean;
};
export type Catalog = {
  tables: Table[];
  relations: Relation[];
  version: number;
  signature: string;
  scope: Scope;
  selected: string[];
  query: boolean;
  changes: string[] | null;
  last: Record<string, string>;
  read_only: boolean;
};
export function selected(scope: Scope, keys: string[], name: string) {
  return scope === "all" || keys.includes(name) === (scope === "selected");
}
export function linkDB(id: string, tab = 0) {
  return databasesPath + "?id=" + encodeURIComponent(id) + "&tab=" + tab;
}
export function databaseName(source: string) {
  return source === "mysql" ? "MySQL" : "PostgreSQL";
}
export function matches(t: Table, word: string) {
  return [t.name, t.label, t.note, t.comment].some((x) =>
    x.toLowerCase().includes(word.trim().toLowerCase()),
  );
}
export function validLink(tables: Table[], r: Relation) {
  function has(name: string, field: string) {
    return tables.some(
      (t) => !t.missing && t.name === name && t.fields.some((f) => !f.missing && f.name === field),
    );
  }
  return has(r.from, r.field) && has(r.to, r.ref);
}
