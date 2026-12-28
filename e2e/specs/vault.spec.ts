import { test, expect } from '@playwright/test';
import { LoginPage } from '../pages/login.page';
import { VaultPage } from '../pages/vault.page';

test.describe('Vault', () => {
  test('wrong PIN is rejected and correct PIN unlocks vault', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL(/\/dashboard/);

    const vault = new VaultPage(page);
    await vault.setPinViaApi('123456');

    try {
      await vault.goto();
      await expect(page.getByText('Enter 6-Digit PIN Code')).toBeVisible({ timeout: 15000 });

      await vault.enterPin('000000');
      await expect(page.getByText('Incorrect PIN code')).toBeVisible({ timeout: 15000 });

      await vault.clearPin();
      await vault.enterPin('123456');

      await expect(page.getByRole('heading', { name: 'Vault', exact: true })).toBeVisible({ timeout: 15000 });
      await expect(page.getByText('Vault decrypted successfully')).toBeVisible();
    } finally {
      await vault.disablePinViaApi();
    }
  });
});
