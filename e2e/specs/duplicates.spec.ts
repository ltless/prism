import { test, expect } from '@playwright/test';
import { LoginPage } from '../pages/login.page';

test.describe('Duplicates', () => {
  test('duplicates page renders empty state or duplicate groups', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL(/\/dashboard/);

    await page.goto('/dashboard/duplicates');
    await expect(page.getByRole('heading', { name: 'Duplicates', exact: true })).toBeVisible({ timeout: 15000 });
    await expect(
      page.getByText('All Clear').or(page.getByRole('button', { name: 'Keep' }).first()).first(),
    ).toBeVisible({ timeout: 15000 });
  });
});
