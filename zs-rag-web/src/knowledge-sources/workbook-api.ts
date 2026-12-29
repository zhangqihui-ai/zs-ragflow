import { api, readSession } from "../session";
export const Books = "/api/v1/workbooks";
export type Column = {
  Name: string;
  Label: string;
  Type: string;
  Inferred: string;
  Note: string;
  Enabled: boolean;
  Invalid: number;
  Examples: string[] | null;
};
export type Sheet = {
  Name: string;
  Label: string;
  Note: string;
  Header: number;
  Rows: number;
  Width: number;
  Fields: Column[];
};
export type Book = {
  id: string;
  name: string;
  revision: number;
  Sheets: Sheet[];
  Number: number;
  Undo: boolean;
  ReadOnly: boolean;
  Links: Record<string, string>;
};
export type Summary = { id: string; name: string; count: number; number: number; rows: number };
export function readBook<T>(path: string, signal: AbortSignal) {
  return api<T>(Books + path, { signal }, readSession());
}
export function writeBook<T>(path: string, payload: object, file?: File, signal?: AbortSignal) {
  const request = JSON.stringify(payload);
  const form = new FormData();
  if (file) {
    form.append("request", request);
    form.append("file", file);
  }
  return api<T>(
    Books + path,
    { method: "POST", body: file ? form : request, signal },
    readSession(),
  );
}
