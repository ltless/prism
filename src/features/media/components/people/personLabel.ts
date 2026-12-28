import type { PersonSummary } from "../../types";

export function personLabel(person: PersonSummary): string {
  return person.name.trim() || "Unnamed person";
}
