import { readSession } from "../session";

function hashToken(input: string): string {
  let hash = 0x811c9dc5;
  for (let i = 0; i < input.length; i += 1) {
    hash ^= input.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return (hash >>> 0).toString(16).padStart(8, "0");
}

export function scopedStorageKey(prefix: string, id: string): string {
  const workspace = sessionStorage.getItem("ragflow.activeWorkspace") || "default";
  const sessionHash = hashToken(readSession() || "anon");
  return `${prefix}:${workspace}:${sessionHash}:${id}`;
}
