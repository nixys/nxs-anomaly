import { expect, test } from '@playwright/test';

// Exercise the actual browser layout without saving or changing a schedule.
for (const locale of ['ru-RU', 'en-US']) {
  test(`schedule field alignment and table containment (${locale})`, async ({ page }) => {
    await page.addInitScript((lang) => localStorage.setItem('nxs-anomaly.locale', lang), locale);
    const schedule = {
      id: 'grid', name: 'Weekly rotation', timezone: 'Asia/Novosibirsk',
      shifts: [{ user_id: '', start_at: '2026-12-13T00:00:00Z', end_at: '2026-12-14T00:00:00Z', recurrence: 'none' }],
    };
    const fixtures: Record<string, unknown> = {
      'auth/me': { id: 'test', kind: 'user', role: 'admin', display_name: 'Admin', team_ids: [],
        permissions: { admin: true, edit: true, read: true, respond: true } },
      'auth/methods': { password: true },
      capabilities: { capabilities: [] },
      schedules: { items: [schedule], total: 1 },
      'schedules/grid': schedule,
      'schedules/grid/on-call': { user_ids: [] },
      'schedules/grid/preview': { segments: [], timezone: schedule.timezone },
    };
    await page.route('**/api/v1/**', (route) => {
      const key = new URL(route.request().url()).pathname.slice('/api/v1/'.length);
      return route.fulfill({ json: fixtures[key] ?? { items: [], total: 0 } });
    });
    await page.route('**/health', (route) => route.fulfill({ json: { status: 'ok' } }));
    await page.setViewportSize({ width: 390, height: 900 });
    await page.goto('/schedules');
    await expect(page.getByText(schedule.name)).toBeVisible();
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
    await page.getByText(schedule.name).click();
    const grids = page.locator('main .nxs-field-grid');
    await expect(grids).toHaveCount(3);
    await page.evaluate(() => document.fonts.ready);
    for (const [width, columns] of [[1440, 4], [1024, 2], [390, 1]]) {
      await page.setViewportSize({ width, height: 900 });
      for (const grid of await grids.all()) {
        await expect.poll(() => grid.locator('.mantine-Input-wrapper').evaluateAll((fields) =>
          fields.map((el) => Math.round(el.getBoundingClientRect().top))
            .map((top, index, tops) => tops.indexOf(top)),
        )).toEqual(Array.from({ length: 4 }, (_, i) => i - (i % columns)));
      }
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    }
  });
}
