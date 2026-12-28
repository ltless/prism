import { connection } from "next/server";
import { goFetch } from "@/lib/api";
import RegisterForm from "./RegisterForm";

export default async function RegisterPage() {
  await connection();
  let requireInvite = true;
  try {
    const cfg = await goFetch<{ require_invite: boolean }>("/api/v1/auth/registration-config");
    requireInvite = cfg.require_invite === true;
  } catch {
    // Fail closed to showing the field when the backend cannot be reached.
  }
  return <RegisterForm requireInvite={requireInvite} />;
}
