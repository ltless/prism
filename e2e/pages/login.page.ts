import type { Page } from '@playwright/test';

export class LoginPage {
  constructor(private page: Page) {}

  async goto() {
    await this.page.goto('/login');
  }

  async login(username: string, password: string) {
    // Specs share a seeded auth session from global setup. Reuse it instead of
    // posting /auth/login again (which would exhaust the per-IP auth limit).
    const me = await this.page.request.get('/api/v1/auth/me');
    if (me.ok()) {
      await this.page.goto('/dashboard');
      await this.page.waitForURL('/dashboard', { timeout: 15000 });
      await this.page.waitForLoadState('networkidle');
      return;
    }

    await this.page.fill('#username', username);
    await this.page.fill('#password', password);
    await this.page.click('button[type="submit"]');
    // Server action calls redirect("/dashboard") on success
    await this.page.waitForURL('/dashboard', { timeout: 15000 });
    await this.page.waitForLoadState('networkidle');
  }
}
