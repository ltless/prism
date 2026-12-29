import { test, expect } from '@playwright/test';
import { LoginPage } from '../pages/login.page';
import { DashboardPage } from '../pages/dashboard.page';
import path from 'path';

test.describe('Bulk selection', () => {
  const TEST_FILE = path.resolve(__dirname, '../fixtures/test-image.jpg');

  test('select items with ctrl-click and move them to trash', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL(/\/dashboard/);

    const dashboard = new DashboardPage(page);
    await dashboard.waitForLibrary();

    const beforeCount = await dashboard.getCardCount();
    let beforeFirstId = await dashboard.getFirstCardId();
    await dashboard.uploadFile(TEST_FILE);
    await dashboard.waitForNewCard(beforeFirstId);
    beforeFirstId = await dashboard.getFirstCardId();
    await dashboard.uploadFile(TEST_FILE);
    await dashboard.waitForNewCard(beforeFirstId);

    // Thumb buttons carry aria-pressed for selection and no title attribute;
    // the hover overlay's favorite button also has aria-pressed + title.
    const thumbs = page.locator('[data-media-id] button[aria-pressed]:not([title])');
    await thumbs.nth(0).click({ modifiers: ['Control'] });
    await thumbs.nth(1).click({ modifiers: ['Control'] });

    // The header and bulk bar both show the count.
    await expect(page.getByText('2 selected').first()).toBeVisible();

    await page.getByRole('button', { name: 'Cancel selection' }).click();
    await expect(page.getByText('2 selected')).toHaveCount(0);

    await thumbs.nth(0).click({ modifiers: ['Control'] });
    await thumbs.nth(1).click({ modifiers: ['Control'] });
    await page.getByRole('button', { name: 'Move selected items to trash' }).click();

    await expect(page.getByText('Move 2 items to Trash?')).toBeVisible();
    await page.getByRole('button', { name: 'Confirm', exact: true }).click();
    await expect(page.getByText('2 items moved to trash')).toBeVisible({ timeout: 15000 });

    await expect.poll(() => page.locator('[data-media-id]').count()).toBeLessThanOrEqual(beforeCount);
  });
});
