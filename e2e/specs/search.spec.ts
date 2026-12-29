import { test, expect } from '@playwright/test';
import { LoginPage } from '../pages/login.page';
import { DashboardPage } from '../pages/dashboard.page';
import path from 'path';

test.describe('Search', () => {
  const TEST_FILE = path.resolve(__dirname, '../fixtures/test-image.jpg');

  test('user can search media by title', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL(/\/dashboard/);

    const dashboard = new DashboardPage(page);
    await dashboard.waitForLibrary();

    // Upload a file first so there's something to search
    const beforeFirstId = await dashboard.getFirstCardId();
    await dashboard.uploadFile(TEST_FILE);
    await dashboard.waitForNewCard(beforeFirstId);

    // Focus search input and type
    const searchInput = page.locator('input[placeholder*="Search"]');
    await searchInput.fill('test');
    await expect(page).toHaveURL(/[?&]q=test(?:&|$)/);

    // Should match at least the uploaded file
    const results = page.locator('[data-media-id]');
    await expect(results.first()).toBeVisible({ timeout: 15000 });
    expect(await results.count()).toBeGreaterThanOrEqual(1);

    // Clear search — should see the unfiltered library again
    await searchInput.clear();
    await expect(page).not.toHaveURL(/[?&]q=/);
    await expect(page.getByRole('heading', { name: 'Library', exact: true })).toBeVisible({ timeout: 15000 });
    await expect(page.locator('[data-media-id]').first()).toBeVisible({ timeout: 15000 });
  });

  test('describe search falls back to keyword without AI embeddings', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL(/\/dashboard/);

    const dashboard = new DashboardPage(page);
    await dashboard.waitForLibrary();

    // Keep this test self-contained rather than relying on a previous spec's
    // uploaded "test-image" surviving in the shared e2e database.
    const beforeFirstId = await dashboard.getFirstCardId();
    await dashboard.uploadFile(TEST_FILE);
    await dashboard.waitForNewCard(beforeFirstId);

    const searchInput = page.locator('input[placeholder*="Search"]');
    await searchInput.fill('test');
    await expect(page).toHaveURL(/[?&]q=test(?:&|$)/);
    await expect(page.locator('[data-media-id]').first()).toBeVisible({ timeout: 15000 });

    // Default mode is describe; the uploaded "test-image" title must still
    // match through the keyword fallback.
    await expect(page.getByRole('button', { name: 'Describe' })).toHaveAttribute('aria-pressed', 'true');
    expect(await page.locator('[data-media-id]').count()).toBeGreaterThanOrEqual(1);

    await page.getByRole('button', { name: 'By name' }).click();
    await expect(page).toHaveURL(/[?&]mode=name(?:&|$)/);
    await expect(page.getByRole('button', { name: 'By name' })).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('[data-media-id]').first()).toBeVisible({ timeout: 15000 });
    expect(await page.locator('[data-media-id]').count()).toBeGreaterThanOrEqual(1);

    // Date field toggle switches to uploaded date without breaking results.
    await page.getByRole('button', { name: 'Uploaded', exact: true }).click();
    await expect(page).toHaveURL(/[?&]date_field=uploaded(?:&|$)/);
    await expect(page.getByRole('button', { name: 'Uploaded', exact: true })).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('[data-media-id]').first()).toBeVisible({ timeout: 15000 });
  });

  test('empty search shows no results', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL(/\/dashboard/);

    const dashboard = new DashboardPage(page);
    await dashboard.waitForLibrary();

    const searchInput = page.locator('input[placeholder*="Search"]');
    const missing = 'zzz_nonexistent_' + Date.now();
    await searchInput.fill(missing);
    await expect(page).toHaveURL(/[?&]q=zzz_nonexistent_/);

    // Describe mode runs semantic search when embeddings are available, so
    // switch to the deterministic title-only mode for a guaranteed empty hit.
    await page.getByRole('button', { name: 'By name' }).click();
    await expect(page).toHaveURL(/[?&]mode=name/);
    await expect(page.getByText(/Nothing for/)).toBeVisible({ timeout: 15000 });

    const results = page.locator('[data-media-id]');
    expect(await results.count()).toBe(0);
  });
});