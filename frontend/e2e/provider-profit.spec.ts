import { test, expect } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { adminApi, signIn, uniqueSuffix } from './helpers';

test('closed month reconciles provider margin across contracts, API, UI and CSV', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const api = await adminApi();
  const post = async (path: string, data: object) => {
    const res = await page.request.post('/api/v1/' + path, { data });
    expect(res.ok(), await res.text()).toBeTruthy();
    return res.json();
  };
  const suffix = uniqueSuffix();
  const team = await post('teams', { name: 'Profit-' + suffix });
  const scope = { team_id: team.id };
  const source = await post('integrations', { ...scope, name: 'Shop-' + suffix });
  const calendar = { timezone: 'UTC', days: [1, 2, 3, 4, 5, 6, 7] };
  const service = await post('business-impact', {
    ...scope,
    ...calendar,
    name: 'Checkout',
    currency: 'RUB',
    rate: 100,
    off_rate: 100,
    start: 0,
    end: 0,
    enabled: true,
    rules: [{ integration_id: source.id, labels: { service: 'shop' }, percent: 100 }],
    objectives: {
      ...calendar,
      target_ppm: 999000,
      ack_minutes: 15,
      response_minutes: 30,
      recovery_minutes: 90,
    },
  });
  const month = new Date(Date.now() - 90 * 86400000).toISOString().slice(0, 7);
  const path = 'business-impact/contracts';
  const base = { ...scope, currency: 'RUB', month };
  const advanced = !!(await (await page.request.get('/api/v1/business-impact')).json()).previous;
  if (!advanced) {
    expect(
      (await page.request.post('/api/v1/' + path, { data: { ...base, action: 'list' } })).ok()
    ).toBeFalsy();
    await api.dispose();
    return;
  }
  await page.goto('/business-impact?team_id=' + team.id);
  await page.getByRole('tab', { name: 'Contracts' }).click();
  await page.getByLabel('Billing month').fill(month);
  for (const id of ['one', 'two']) {
    await page.getByRole('button', { name: 'New contract' }).click();
    await page.getByLabel('Contract ID').fill(id);
    await page.getByLabel('Customer ID').fill(id);
    await page.getByLabel('Customer name').fill('Shop');
    await page.getByLabel('Monthly fee (minor units) · RUB').fill('30000000');
    await page.getByLabel('Credit cap (bp)').fill('2000');
    await expect(page.getByRole('combobox', { name: 'Service', exact: true })).toHaveValue(service.id);
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByRole('button', { name: `Shop (${id})` })).toBeVisible();
  }
  for (const status of ['firing', 'resolved']) {
    const res = await api.post('/integrations/v1/webhook/' + source.key, {
      data: {
        status,
        title: 'Shop down',
        labels: { service: 'shop' },
        starts_at: month + '-01T00:00:00Z',
        ends_at: status === 'resolved' ? month + '-01T00:48:00Z' : undefined,
      },
    });
    expect(res.ok()).toBeTruthy();
  }
  await api.dispose();
  const { report } = await post(path, { ...base, action: 'report', contract_id: 'one' });
  expect(report.calculated).toBe(3000000);
  await post(path, {
    ...base,
    action: 'close',
    contract_id: 'one',
    contract_revision: 1,
    period_revision: 0,
    expected_calculated: 3000000,
    complete: true,
    event_id: 'close',
  });
  const before = {
    volume: 10,
    cost: 60000,
    incidents: 20,
    missed: 0,
    p95_seconds: 30,
    breaches: 1,
    merges: 10,
    wrong: 2,
  };
  const improvements = [
    {
      id: 'cpu',
      kind: 'rule',
      source: 'HighCPU',
      owner: 'ops',
      due: '2027-01-10',
      risk: 'missed outage',
      investment: 2400000,
      monthly_savings: 4500000,
      monthly_cost: 500000,
      pilot: {
        unit: 'shift',
        synthetic: true,
        rollback: 'restore v1',
        before,
        after: { ...before, cost: 42000, wrong: 1 },
      },
    },
  ];
  const data = await post(path, {
    ...base,
    action: 'save_costs',
    book: {
      revision: 0,
      complete: true,
      episodes: {},
      improvements,
      items: [{ kind: 'infra', id: 'bill', amount: 20400000, fixed: true, shares: { one: 5000, two: 5000 } }],
    },
  });
  expect(data.improvements[0]).toMatchObject({ payback: 0.6, effect: { status: 'improved', saving: 1800 } });
  expect(data.profits.one).toMatchObject({ result: 16800000, margin: 0.56, complete: true });
  expect(data.profits.two).toMatchObject({ compensation: 0, complete: false });
  await page.goto('/business-impact?team_id=' + team.id);
  await page.getByRole('tab', { name: 'Contracts' }).click();
  await page.getByLabel('Billing month').fill(month);
  await page.getByRole('button', { name: /Shop \(one\)/ }).click();
  await expect(page.getByText('Result 168000 · 56.00%')).toBeVisible();
  await page.getByText(/HighCPU.*0.60/).click();
  await expect(page.getByText('Synthetic pilot · improved · shift')).toBeVisible();
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'CSV · Provider profitability' }).click();
  const csv = await readFile(await (await download).path(), 'utf8');
  expect(csv).toContain('"one";"one";"RUB";"30000000";"10200000";"0";"3000000";"16800000";"0.56";"true"');
  expect(csv).not.toContain('"two"');

  await page.getByRole('button', { name: 'Edit team expenses' }).click();
  await page.getByLabel('one · Share (bp)').fill('4000');
  await page.getByLabel('two · Share (bp)').fill('6000');
  await page.getByLabel('one · Planned cost (minor units)').fill('10200000');
  const save = page.getByRole('button', { name: 'Save', exact: true });
  await expect(save).toBeDisabled();
  await page.getByRole('button', { name: 'Preview', exact: true }).click();
  await expect(save).toBeEnabled();
  await save.click();
  await expect(save).toHaveCount(0);
  await post(path, {
    ...base, action: 'close', contract_id: 'two', contract_revision: 1,
    period_revision: 0, expected_calculated: 3000000, complete: true, event_id: 'close-two',
  });
  await page.getByRole('button', { name: 'Review current team costs' }).click();
  await expect(page.getByText('Preview · v1 · RUB')).toBeVisible();
  const confirm = page.getByLabel('Confirm the amounts for all contracts');
  if (process.env.PROVIDER_COST_FINALIZATION !== 'true') {
    await expect(confirm).toHaveCount(0);
    return;
  }
  await confirm.check();
  await page.getByRole('button', { name: 'Save reviewed calculation' }).click();
  await expect(page.getByText('Saved team cost calculation · v1 · RUB')).toBeVisible();
  const file = page.waitForEvent('download');
  await page.getByRole('button', { name: 'JSON · v1' }).click();
  const snapshot = JSON.parse(await readFile(await (await file).path(), 'utf8'));
  expect(snapshot.book.planned_costs.one).toBe(10200000);
  expect(snapshot.losses).toHaveLength(1);
  // Both contracts cover this outage. Keep the loss unassigned and count it once.
  expect(snapshot.summary.filter((row: { dimension: string }) => row.dimension === 'contract')).toEqual([
    expect.objectContaining({ id: '', loss: 4800, result: 0 }),
    expect.objectContaining({ id: 'one', loss: 0, plan: 10200000 }),
    expect.objectContaining({ id: 'two', loss: 0 }),
  ]);
  expect(snapshot.profits.one.result).toBe(18840000);
  expect(snapshot.profits.two.result).toBe(14760000);
});
