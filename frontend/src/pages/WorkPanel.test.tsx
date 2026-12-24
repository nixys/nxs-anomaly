import { MantineProvider } from '@mantine/core';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { expect, it, vi } from 'vitest';
import { WorkPanel, rankRules, workSummary, pilotPeriod, pilotChange, pilotWarning } from './WorkPanel';

it('reconciles by service and rule without duplicating an episode for each attempt', () => {
  const entry = {
    id: 'one',
    team_id: 'ops',
    episode_id: 'a',
    group_id: 'g',
    start: '2026-01-01T00:00:00Z',
    service: 'Checkout',
    integration_id: 'i',
    rule: '=injection',
    currency: 'RUB' as const,
    source: 'shift',
  };
  const report = {
    quality: {},
    episodes: { a: 'g', b: 'g2', c: 'g3' },
    currency: entry.currency,
    total: 206000,
    entries: [
      entry,
      { ...entry, id: 'two', source: 'sms' },
      { ...entry, id: 'three', episode_id: 'b', group_id: 'g2' },
    ],
    rows: {
      a: { labor: 125000, seconds: 1500, channel: 6000 },
      b: { labor: 75000, seconds: 900, channel: 0 },
    },
  };
  const all = workSummary(report, null);
  expect(all.total).toBe(report.total);
  expect(all.totals).toEqual([
    { service: 'Checkout', rule: '=injection', labor: 200000, seconds: 2400, channel: 6000 },
  ]);
  expect(all.csv.split('\r\n')).toHaveLength(4);
  expect(all.missing).toEqual([['c', 'g3']]);
  expect(all.csv).toContain('"g3";"c";"";"";"";"RUB";"";"";""');
  expect(all.csv).toContain('"\'=injection"');
  const group = workSummary(report, 'g');
  expect(group.total).toBe(131000);
  expect(group.csv).not.toContain('g2');
});

it('synthetic pilot: reconciles ten episodes, six reviews and three noisy pages with CSV', () => {
  const entries = Array.from({ length: 10 }, (_, i) => ({
    id: 'charge' + i,
    episode_id: 'e' + i,
    group_id: 'g' + (i % 8),
    team_id: 'ops',
    service: 'Checkout',
    integration_id: 'i',
    rule: 'HighCPU',
    currency: 'RUB' as const,
    source: 'pilot',
    channel: 6000,
    start: '2026-01-01T00:00:00Z',
  }));
  const report = {
    total: 60000,
    currency: 'RUB' as const,
    entries,
    episodes: Object.fromEntries(entries.map((e) => [e.episode_id, e.group_id])),
    rows: Object.fromEntries(
      entries.map((e) => [e.episode_id, { labor: 0, seconds: 0, channel: e.channel }])
    ),
    quality: Object.fromEntries(
      entries.map((e, i) => [
        e.episode_id,
        {
          ...e,
          category: i < 3 ? 'false_positive' : i < 6 ? 'action' : 'unknown',
          first_useful: i === 3,
          night_pages: i < 2 ? 1 : 0,
        },
      ])
    ),
  };
  const load = { integration: 'i', service: 'Checkout', rule: 'HighCPU', events: 1002, test_events: 2,
    identified: 1000, interruptions: 100, delivered: 120, unknown: 0, night: 1, reviewed: 90, noise: 40 };
  const a = pilotPeriod([load], report);
  const b = pilotPeriod([{ ...load, events: 2002, identified: 2000, noise: 68 }], report);
  expect([a.rate, b.rate, pilotChange(a, b), a.channel]).toEqual([40, 34, 15, 18000]);
  expect(pilotWarning(a, b)).toBe('history.small');
  expect(pilotWarning(a, { ...b, coverage: 0.3 })).toBe('history.regression');
  expect(pilotChange(a, pilotPeriod([{ ...load, identified: 999 }], report))).toBeNull();
  expect(pilotChange({ ...a, rate: 0 }, b)).toBeNull();
  expect(pilotPeriod([], report).rate).toBeNull();
  const [v] = rankRules(report, null);
  expect(v.known / v.sample).toBe(0.6);
  expect(v.noisy / v.known).toBe(0.5);
  expect(v.sample - v.groups.size).toBe(2);
  expect([v.night, v.first, v.unknownCost, v.noiseCost, v.total]).toEqual([2, 1, 24000, 18000, 60000]);
  const csv = workSummary(report, null).csv.split('\r\n').slice(1);
  expect(csv).toHaveLength(10);
  expect(
    csv
      .filter((line) => line.includes('false_positive'))
      .reduce((n, line) => n + Number(line.split(';')[9].slice(1, -1)), 0)
  ).toBe(v.noiseCost);
});

const submit = vi.fn();
const read = vi.fn();
vi.mock('../api/client', () => ({
  api: { get: (...args: unknown[]) => read(...args), post: (...args: unknown[]) => submit(...args) },
}));

it('preserves the original timestamp and refreshes profit after a fee correction', async () => {
  const user = userEvent.setup();
  const client = new QueryClient();
  const profitKey = ['contracts', 'operator', 'ops', '2026-01', 'expenses', 'RUB'];
  client.setQueryData(profitKey, {});
  const entry = {
    id: 'sms',
    team_id: 'ops',
    episode_id: 'a',
    group_id: 'g',
    start: '2026-01-01T01:12:34.125Z',
    source: 'SMS',
    channel: 25,
    revision: 1,
    currency: 'RUB',
  };
  read.mockResolvedValue({
    currency: 'RUB',
    entries: [entry],
    quality: {},
    episodes: { a: 'g' },
    rows: { a: { labor: 0, channel: 25, seconds: 0 } },
  });
  render(
    <MantineProvider env="test">
      <QueryClientProvider client={client}>
        <WorkPanel
          team="ops"
          actor="operator"
          currency="RUB"
          from="2026-01-01T00:00:00Z"
          to="2026-02-01T00:00:00Z"
          group={null}
          episode={null}
          edit
        />
      </QueryClientProvider>
    </MantineProvider>
  );
  await user.click(await screen.findByRole('button', { name: /Correct|Исправить/ }));
  const input = screen.getByRole('spinbutton');
  await user.clear(input);
  await user.type(input, '37');
  await user.click(screen.getByRole('button', { name: /Save|Сохранить/ }));
  await waitFor(() =>
    expect(submit).toHaveBeenCalledWith(
      '/api/v1/business-impact/work',
      expect.objectContaining({ start: entry.start, channel: 37 })
    )
  );
  await waitFor(() => expect(client.getQueryState(profitKey)?.isInvalidated).toBe(true));
});

vi.mock('../components/ReferenceSelect', () => ({
  ReferenceSelect: ({ onChange }: { onChange: (id: string) => void }) =>
    <button type="button" onClick={() => onChange('u')}>Select engineer</button>,
}));

it('posts a quote without saving until the operator explicitly confirms it', async () => {
  const user = userEvent.setup();
  submit.mockReset();
  read.mockResolvedValue({ currency: 'RUB', entries: [], quality: {}, episodes: { a: 'g' }, rows: {} });
  const segment = {
    start: '2026-01-01T10:00:31Z', end: '2026-01-01T10:20:31Z', team_id: 'ops',
    episode_id: 'a', group_id: 'g', user_id: 'u', hourly: 150000, source: 'incident/i/primary', currency: 'RUB',
  };
  submit.mockResolvedValueOnce({ status: 'estimate', labor: 50000, segments: [segment] });
  render(<MantineProvider env="test"><QueryClientProvider client={new QueryClient()}>
    <WorkPanel team="ops" actor="operator" currency="RUB" from="2026-01-01T00:00:00Z"
      to="2026-02-01T00:00:00Z" group="g" episode="a" edit />
  </QueryClientProvider></MantineProvider>);
  await user.click(await screen.findByText('Select engineer'));
  await user.click(screen.getByText('Cost estimate'));
  await user.type(screen.getByLabelText('Incident ID'), 'i');
  await user.type(screen.getAllByLabelText(/Hourly rate/).slice(-1)[0], '150000');
  await user.click(screen.getByRole('button', { name: 'Preview' }));
  const save = await screen.findByRole('button', { name: 'Save confirmed estimate' });
  expect(save).toBeDisabled();
  expect(submit).toHaveBeenCalledTimes(1);
  expect(submit.mock.calls[0][1].estimate).toBe(true);
  await user.click(screen.getByLabelText('Confirm estimated work'));
  await user.click(save);
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(2));
  expect(submit.mock.calls[1][1]).toMatchObject(segment);
});
