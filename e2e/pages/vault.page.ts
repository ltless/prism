import type { Page } from '@playwright/test';

export class VaultPage {
  constructor(private page: Page) {}

  async goto() {
    await this.page.goto('/dashboard/vault');
  }

  async enterPin(pin: string) {
    for (const digit of pin) {
      await this.page.getByRole('button', { name: digit, exact: true }).click();
    }
  }

  async clearPin() {
    await this.page.getByRole('button', { name: 'Clear' }).click();
  }

  private sameOriginHeaders(): Record<string, string> {
    const current = this.page.url();
    if (!current.startsWith('http://') && !current.startsWith('https://')) return {};
    // The Next.js CSRF middleware rejects mutating requests with neither an
    // Origin nor a Referer header, and page.request does not add either one.
    return { Origin: new URL(current).origin };
  }

  async setPinViaApi(pin: string) {
    const res = await this.page.request.post('/api/v1/users/me/vault-pin', {
      data: { pin },
      headers: this.sameOriginHeaders(),
    });
    if (!res.ok()) {
      throw new Error(`set vault pin failed: ${res.status()} ${await res.text()}`);
    }
  }

  async disablePinViaApi() {
    await this.page.request.delete('/api/v1/users/me/vault-pin', {
      headers: this.sameOriginHeaders(),
    });
  }
}
