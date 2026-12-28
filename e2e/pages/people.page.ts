import type { Page } from '@playwright/test';

export class PeoplePage {
  constructor(private page: Page) {}

  async goto() {
    await this.page.goto('/dashboard/people');
  }

  personCards() {
    return this.page.locator('a[href^="/dashboard/people?person="]');
  }

  firstPerson() {
    return this.personCards().first();
  }
}
