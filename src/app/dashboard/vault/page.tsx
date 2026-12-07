import VaultLibraryClient from "@/features/media/components/VaultLibraryClient";
import { getVaultPinStatusAction } from "@/features/profile/services/profileActions";
import { getDashboardFolders } from "../folders";

// F1: vault items are NOT fetched here. The vault is locked server-side until
// the PIN is verified, so the list is fetched only after unlock (client-side,
// via getVaultMediaAction, which carries the unlock token).
export default async function VaultPage() {
  const [folders, statusRes] = await Promise.all([
    getDashboardFolders(),
    getVaultPinStatusAction(),
  ]);

  const hasPin = statusRes.success ? !!statusRes.hasPin : false;

  return (
    <VaultLibraryClient
      initialItems={[]}
      folders={folders}
      hasPin={hasPin}
    />
  );
}