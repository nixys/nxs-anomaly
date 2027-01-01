import { MantineProvider } from '@mantine/core';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { EscalationStep } from '../api/types';
import { currentSchedule } from './chain-sentence';
import { EscalationChainsPage } from './EscalationChainsPage';

// A chain is the answer to "who gets woken, in what order, and how long do we
// wait between". This page is where that answer is read, and the two states it
// has to distinguish are a chain that pages somebody and a chain that pages
// nobody — which look identical if the step list is not rendered.

const get = vi.fn();

vi.mock('../api/client', () => ({
  api: {
    get: (...args: unknown[]) => get(...args),
    post: vi.fn(),
    put: vi.fn(),
    patch: vi.fn(),
    delete: vi.fn(),
  },
  ApiError: class ApiError extends Error {},
}));

vi.mock('@mantine/notifications', () => ({
  notifications: { show: vi.fn(), hide: vi.fn() },
}));

function chain(id: string, steps: Record<string, unknown>[] = []) {
  return {
    id,
    name: `Chain ${id}`,
    steps,
    created_at: '2026-06-01T00:00:00Z',
    updated_at: '2026-06-01T00:00:00Z',
  };
}

function renderPage(items: ReturnType<typeof chain>[]) {
  get.mockImplementation((path: string, params?: { ids?: string }) => {
    if (path.startsWith('/api/v1/escalation-chains')) {
      return Promise.resolve({ items, total: items.length });
    }
    if (path === '/api/v1/schedules' && params?.ids === 'sch-1') {
      return Promise.resolve({ items: [{ id: 'sch-1', name: 'TeamS' }], total: 1 });
    }
    if (path === '/api/v1/teams' && params?.ids === 'team-1') {
      return Promise.resolve({
        items: [{ id: 'team-1', name: 'Operations', member_ids: ['usr-3', 'usr-4'] }],
        total: 1,
      });
    }
    if (path === '/api/v1/users') {
      const users = [{ id: 'usr-3', name: 'Rita' }, { id: 'usr-4', name: 'Alex' }];
      const items = users.filter(({ id }) => params?.ids?.split(',').includes(id));
      return Promise.resolve({ items, total: items.length });
    }
    if (path === '/api/v1/on-call') {
      return Promise.resolve({ at: '2026-12-19T05:00:00Z', items: [
        { schedule_id: 'sch-1', user_id: 'usr-1', name: 'Ada' },
        { schedule_id: 'sch-2', user_id: 'usr-2', name: 'Sam' },
      ] });
    }
    return Promise.resolve({ items: [], total: 0 });
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <MantineProvider env="test">
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <EscalationChainsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </MantineProvider>,
  );
}

beforeEach(() => vi.clearAllMocks());

describe('EscalationChainsPage', () => {
  it('configures native tracker credentials and the Yandex organization', async () => {
    const user = userEvent.setup();
    renderPage([chain('a', [{ kind: 'CREATE_ISSUE', tracker_type: 'jira' }])]);
    await user.click(await screen.findByRole('button', { name: 'Edit steps' }));
    expect(await screen.findByLabelText('Jira issue type')).toBeInTheDocument();
    expect(screen.queryByLabelText('Token')).not.toBeInTheDocument();
    await user.click(screen.getByRole('combobox', { name: 'Tracker type' }));
    await user.click(await screen.findByRole('option', { name: 'Yandex Tracker' }));
    await user.type(await screen.findByLabelText(/Yandex 360 organization ID/), '42');
    expect(screen.getByLabelText(/Yandex Identity Hub organization ID/)).toBeDisabled();
    expect(screen.queryByLabelText('Jira issue type')).not.toBeInTheDocument();
  });

  it('lists chains with how many steps each has', async () => {
    renderPage([
      chain('a', [{ id: 's1', kind: 'NOTIFY_SCHEDULE' }, { id: 's2', kind: 'WAIT' }]),
    ]);

    expect(await screen.findByText('Chain a')).toBeInTheDocument();
    expect(screen.getByText('2 steps')).toBeInTheDocument();
  });

  it('reads the chain as a sentence, in order, because the order is the escalation', async () => {
    renderPage([
      chain('a', [
        { id: 's1', kind: 'NOTIFY_SCHEDULE', schedule_id: 'sch-1' },
        { id: 's2', kind: 'WAIT', delay_minutes: 5 },
        { id: 's3', kind: 'NOTIFY_TEAM', team_id: 'team-1' },
      ]),
    ]);

    // The card used to print the wire names of the step kinds — the constants
    // from the source — with the one fact that matters missing: who. A chain
    // read out of order is a different chain, so the order still has to be
    // visible, now as the order of the phrases.
    const card = (await screen.findByText('Chain a')).closest('.mantine-Paper-root');
    const text = card?.textContent ?? '';
    expect(text).toContain('page whoever is on call in');
    expect(text).toContain('wait 5 min');
    expect(text).toContain('page the');
    expect(text.indexOf('wait 5 min')).toBeGreaterThan(text.indexOf('page whoever is on call in'));
    expect(text).not.toContain('NOTIFY_SCHEDULE');
  });

  it('names the selected schedule and previews its current on-call recipient', async () => {
    const user = userEvent.setup();
    renderPage([chain('a', [{ kind: 'NOTIFY_SCHEDULE', schedule_id: 'sch-1' }])]);

    expect(await screen.findByText('page whoever is on call in TeamS')).toBeInTheDocument();
    expect(screen.queryByText(/reaches nobody/i)).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Who this pages now' }));
    expect(await screen.findByText('Ada')).toBeInTheDocument();
    expect(screen.queryByText('Sam')).not.toBeInTheDocument();
  });

  it('previews only the other schedule on a weekend even if both have a duty engineer', async () => {
    renderPage([chain('a', [{
      kind: 'NOTIFY_SCHEDULE', schedule_id: 'sch-1',
      time_window: {
        timezone: 'Asia/Novosibirsk', start: '09:00', end: '18:00',
        days: ['mon', 'tue', 'wed', 'thu', 'fri'], outside_schedule_id: 'sch-2',
      },
    }])]);
    await userEvent.click(await screen.findByRole('button', { name: 'Who this pages now' }));
    expect(await screen.findByText('Sam')).toBeInTheDocument();
    expect(screen.queryByText('Ada')).not.toBeInTheDocument();
  });

  it('assigns the part after midnight to the weekday the window started', () => {
    const step: EscalationStep = {
      kind: 'NOTIFY_SCHEDULE', schedule_id: 'first',
      time_window: {
        timezone: 'Asia/Novosibirsk', start: '22:00', end: '06:00',
        days: ['fri'], outside_schedule_id: 'other',
      },
    };
    expect(currentSchedule(step, '2026-12-18T15:00:00Z')).toBe('first');
    expect(currentSchedule(step, '2026-12-18T22:59:59Z')).toBe('first');
    expect(currentSchedule(step, '2026-12-18T23:00:00Z')).toBe('other');
    expect(currentSchedule(step, '2026-12-19T15:00:00Z')).toBe('other');
  });

  it('names the selected team and previews its members as recipients', async () => {
    const user = userEvent.setup();
    renderPage([chain('a', [{ kind: 'NOTIFY_TEAM', team_id: 'team-1' }])]);

    expect(await screen.findByText('page the Operations team')).toBeInTheDocument();
    expect(screen.queryByText(/reaches nobody/i)).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Who this pages now' }));
    expect(await screen.findByText('Rita')).toBeInTheDocument();
    expect(screen.getByText('Alex')).toBeInTheDocument();
    expect(screen.queryByText('Ada')).not.toBeInTheDocument();
  });

  it('says outright when a chain reaches nobody', async () => {
    renderPage([chain('a', [{ id: 's1', kind: 'NOTIFY_USER', user_ids: [] }])]);

    // A chain whose notifying steps name nobody looks exactly like a working one
    // until an incident proves otherwise.
    expect(await screen.findByText(/reaches nobody/i)).toBeInTheDocument();
  });

  it('says a chain with no steps is a draft', async () => {
    renderPage([chain('empty')]);

    // A chain with no steps pages nobody. Rendering it like any other chain
    // would make "attached and silent" look exactly like "attached and working".
    expect(await screen.findByText(/draft chain/i)).toBeInTheDocument();
    expect(screen.getByText('0 steps')).toBeInTheDocument();
  });

  it('shows an empty state on a fresh installation', async () => {
    renderPage([]);

    expect(await screen.findByText(/no escalation chains yet/i)).toBeInTheDocument();
  });

  it('surfaces a failed query instead of an empty list', async () => {
    get.mockRejectedValue(new Error('chains unreachable'));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <MantineProvider env="test">
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <EscalationChainsPage />
          </MemoryRouter>
        </QueryClientProvider>
      </MantineProvider>,
    );

    expect(await screen.findByText(/chains unreachable/i)).toBeInTheDocument();
  });
});
