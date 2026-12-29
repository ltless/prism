import { test, expect } from '@playwright/test';
import { LoginPage } from '../pages/login.page';
import { PeoplePage } from '../pages/people.page';

test.describe('People', () => {
  test('renders people list or empty state', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL(/\/dashboard/);

    const people = new PeoplePage(page);
    await people.goto();

    await expect(page.getByRole('heading', { name: 'People', exact: true })).toBeVisible();
    await expect(
      page.getByText('No people yet').or(people.firstPerson()).first(),
    ).toBeVisible({ timeout: 15000 });
  });

  test('unknown person shows not-found state', async ({ page }) => {
    const login = new LoginPage(page);
    await login.goto();
    await login.login('e2euser', 'testpass123');
    await expect(page).toHaveURL(/\/dashboard/);

    await page.goto('/dashboard/people?person=00000000-0000-0000-0000-000000000000');
    const main = page.locator('#main-content');
    await expect(main.getByText('Person not found')).toBeVisible({ timeout: 15000 });
    await expect(main.getByRole('link', { name: 'Back to people' })).toBeVisible();
  });
});
