import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MantineProvider } from '@mantine/core';
import { useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { components } from '../api/schema';
import { it, expect, vi } from 'vitest';
import { contractCSV, ContractTerms, CostEditor, costCSV } from './ContractPanel';

it('exports one settlement with all evidence and avoids spreadsheet formulas', () => {
  const contract = {
    team_id: 'a',
    customer_id: 'c1',
    customer_name: '=test',
    contract_id: 'D',
    revision: 2,
    effective_month: '2026-04',
    timezone: 'UTC',
    currency: 'RUB' as const,
    fee: 10000000,
    cap_bp: 1000,
    combine: 'highest' as const,
    obligations: [],
  };
  const line = {
    service_id: 'svc',
    availability: {
      status: 'breached' as const,
      unit: 'seconds' as const,
      eligible: 2592000,
      bad: 2880,
      budget: 2592,
      remaining: -288,
      sli: 99.89,
      burn: 1.11,
    },
    credit_bp: 1000,
    signals: [],
    exclusions: [],
    manual_review_ids: ['o'],
  };
  const report = {
    contract,
    month: '2026-04',
    lines: [line, { ...line, service_id: 'b' }],
    status: 'confirmed' as const,
    revision: 1,
    calculated: 1000000,
    confirmed: 1000000,
    event_id: 'close',
    by: 'manager',
    note: 'ok',
    from: '2026-04-01',
    to: '2026-05-01',
  };
  const csv = contractCSV({ contracts: [contract], report });
  expect(csv.split('\r\n')).toHaveLength(2);
  expect(csv).toContain("'=test");
  expect(csv).toContain('manual_review_ids');
  expect(csv).toContain('"1000000";"1000000"');
});

it('edits terms without changing identifiers or dropping service evidence', async () => {
  function Example() {
    const [value, setValue] = useState<components['schemas']['Contract']>({
      team_id: 'ops', contract_id: 'A', customer_id: 'one', customer_name: 'One',
      revision: 1, currency: 'RUB', effective_month: '2026-01', timezone: 'UTC',
      fee: 10000, cap_bp: 5000, combine: 'highest',
      obligations: [{ service_id: 'db', sources: ['signal'], levels: [{ below_ppm: 999000, credit_bp: 100 }] }],
    });
    return <>
      <ContractTerms value={value} onChange={setValue} services={['db', 'api']} />
      <output>{JSON.stringify(value.obligations)}</output>
    </>;
  }
  render(<MantineProvider env="test"><Example /></MantineProvider>);
  expect(screen.getByDisplayValue('A')).toHaveAttribute('readonly');
  await userEvent.click(screen.getByRole('button', { name: 'Add threshold' }));
  await userEvent.click(screen.getByRole('button', { name: 'Add service' }));
  const items = JSON.parse(screen.getByRole('status').textContent!);
  expect(items[0].levels).toHaveLength(2);
  expect(items[0].sources).toEqual(['signal']);
  expect(items[1].service_id).toEqual('api');
});

it('requires a current preview and retains seconds and untouched book fields', async () => {
  const preview = vi.fn().mockResolvedValue({
    contracts: [], allocation: { total: 100, unassigned: 0 },
    source_windows: [{
      cluster: 'west', hours: 2, expected: 24, sources: ['market'], rules: ['2026-01'],
      runs: [{
        finished: '2026-01-03T00:00:00Z', source: 'market', reason: 'cancelled',
        from: '2026-01-01T00:00:00Z', to: '2026-01-02T00:00:00Z', requests: 3, remaining: 22,
      }],
    }],
  });
  const save = vi.fn();
  const shift = {
    id: 's', kind: 'shift', amount: 100, fixed: true, user_id: 'usr',
    start: '2026-01-01T10:00:37Z', end: '2026-01-01T11:00:13Z', shares: { A: 6000, B: 4000 },
  };
  const draft = { items: [shift], episodes: {}, revision: 1, complete: true, future: 'keep' };
  function Example() {
    const [book, change] = useState<components['schemas']['ProviderBook']>(draft);
    const contracts = ['A', 'B'].map((contract_id) => ({ contract_id } as components['schemas']['Contract']));
    return <CostEditor data={{ contracts }} book={book} change={change} busy={false}
      preview={preview} save={save} cancel={() => {}} />;
  }
  render(<MantineProvider env="test"><QueryClientProvider client={new QueryClient()}><Example /></QueryClientProvider></MantineProvider>);
  const user = userEvent.setup();
  const button = screen.getByRole('button', { name: 'Save' });
  expect(button).toBeDisabled();
  await user.type(screen.getByLabelText(/A · Planned cost/), '100');
  await user.click(screen.getByRole('button', { name: 'Preview' }));
  expect(await screen.findByText(/market · Cancelled · Requests 3 · Remaining 22/)).toBeVisible();
  expect(preview.mock.calls[0][0]).toMatchObject({ future: 'keep', items: [shift], planned_costs: { A: 100 } });
  expect(button).toBeEnabled();
  await user.type(screen.getByLabelText(/B · Planned cost/), '200');
  expect(button).toBeDisabled();
  expect(save).not.toHaveBeenCalled();
});

it('exports the selected revision and leaves zero-revenue margin undefined', () => {
  const csv = costCSV({ team_id: 'ops', currency: 'RUB', month: '2026-01', revision: 2, input_version: 'x',
    algorithm: 'v2', profits: {}, summary: [{ dimension: 'contract', id: 'A', fee: 0, expense: 25,
      compensation: 0, result: -25, loss: 0, plan: 0 }] });
  expect(csv).toContain('"RUB";"2";"contract";"A"');
  expect(csv).toMatch(/;"";"0"$/);
});
