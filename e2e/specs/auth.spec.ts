import { test, expect } from '@playwright/test';
import { LoginPage } from '../pages/login.page';

// These specs exercise the unauthenticated flow; ignore the suite's seeded
// e2euser session.
test.use({ storageState: { cookies: [], origins: [] } });

test.describe('Authentication', () => {
  test('redirects unauthenticated user to login', async ({ page }) => {
    await page.goto('/dashboard');
    await expect(page).toHaveURL(/\/login/);
  });

  test('logs in with valid credentials', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await expect(page.locator('#username')).toBeVisible();
    await expect(page.locator('#password')).toBeVisible();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL('/dashboard');
  });
});
