import { MantineProvider } from '@mantine/core';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ReadinessPage } from './ReadinessPage';
import { I18nProvider } from '../i18n/I18nProvider';
import userEvent from '@testing-library/user-event';

// This page answers one question — "if an alert arrived right now, would anybody
// actually be paged?" — and the dangerous way for it to be wrong is optimism: a
// deployment that is not ready must not read as ready.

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

// The acknowledgement control asks who is looking before it decides whether to
// offer itself, so the page needs an identity even when there is nothing to
// acknowledge: the hook runs before the early return.
vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => ({
    identity: {
      id: 'usr-me',
      kind: 'user',
      display_name: 'me',
      role: 'admin',
      permissions: { read: true, respond: true, edit: true, admin: true },
      team_scoped: false,
      team_ids: [],
    },
  }),
}));

function readiness(overrides: Record<string, unknown> = {}) {
  return {
    production_ready: true,
    blockers: 0,
    checks: [
      {
        key: 'database',
        title: 'Database reachable',
        detail: 'The store answered a ping.',
        severity: 'ok',
      },
    ],
    acknowledgement: null,
    ...overrides,
  };
}

function renderPage(data: Record<string, unknown>) {
  get.mockImplementation((path: string) => {
    if (path === '/api/v1/readiness') return Promise.resolve(data);
    return Promise.resolve({ items: [], total: 0 });
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <MantineProvider env="test">
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <I18nProvider><ReadinessPage /></I18nProvider>
        </MemoryRouter>
      </QueryClientProvider>
    </MantineProvider>,
  );
}

beforeEach(() => { vi.clearAllMocks(); localStorage.clear(); localStorage.setItem('nxs-anomaly.locale', 'en-US'); });

describe('ReadinessPage', () => {
  it('distinguishes measured zero from missing HA and delivery data', async () => {
    renderPage(readiness({
      replication: { connected: 2, streaming: 2, synchronous: 1, sync_waiters: 0, replay_bytes: 4096, flush_ms: null, full_visibility: true },
      attempts_available: true,
      channel_diagnostics: [
        { channel: 'telegram', transport: 'configured', delivered: 8, failed: 2, skipped: 3, retries: 1, denied: 1, rate_limited: 0, p95_ms: 41 },
        { channel: 'sms', transport: 'blocked', delivered: 0, failed: 0, skipped: 0, retries: 0, denied: 0, rate_limited: 0, p95_ms: null },
      ],
    }));
    expect(await screen.findByText('PostgreSQL replication')).toBeVisible();
    expect(screen.getByText('4,096')).toBeVisible();
    expect(screen.getByText('80%')).toBeVisible();
    expect(screen.getByText('Blocked by policy')).toBeVisible();
    expect(screen.queryByText('0%')).not.toBeInTheDocument();
    expect(get).toHaveBeenCalledWith('/api/v1/readiness', { diagnostics: true }, expect.anything());
  });

  it('does not present a failed diagnostics query as zero failures', async () => {
    renderPage(readiness({
      attempts_available: false,
      channel_diagnostics: [{ channel: 'telegram', transport: 'missing', reason: 'Missing token' }],
    }));
    expect(await screen.findByText('Missing token')).toBeVisible();
    expect(screen.getAllByText('Statistics unavailable')).toHaveLength(2);
  });

  it('distinguishes recent streams from the configured fallback', async () => {
    renderPage(readiness({
      on_call_contacts: [
        { user_id: 'usr-1', name: 'Alex', channels: ['sms'], recent_stream: false },
        { user_id: 'usr-2', name: 'Sam', channels: ['telegram', 'call'], recent_stream: true },
      ],
    }));
    expect(await screen.findByText('No recent SSE')).toBeInTheDocument();
    expect(screen.getByText('Recent SSE')).toBeInTheDocument();
    expect(screen.getAllByText('Check fallback')).toHaveLength(1);
  });

  it('renders each check with its detail', async () => {
    renderPage(
      readiness({
        checks: [
          { key: 'database', title: 'Database reachable', detail: 'The store answered a ping.', severity: 'ok' },
          { key: 'worker', title: 'Worker is cycling', detail: 'Last cycle 3s ago.', severity: 'ok' },
        ],
      }),
    );

    expect(await screen.findByText('Database reachable')).toBeInTheDocument();
    expect(screen.getByText('Worker is cycling')).toBeInTheDocument();
    // The detail is the part that says *why* a check passed or failed; a title
    // alone turns this page into a row of coloured dots.
    expect(screen.getByText('Last cycle 3s ago.')).toBeInTheDocument();
  });

  it('says plainly when the deployment is not ready', async () => {
    renderPage(
      readiness({
        production_ready: false,
        blockers: 2,
        checks: [
          {
            key: 'responders',
            title: 'Every on-call user is reachable',
            detail: 'Two users have no notification target.',
            severity: 'blocker',
          },
        ],
      }),
    );

    expect(await screen.findByText(/not ready/i)).toBeInTheDocument();
    expect(screen.getByText('blocked')).toBeInTheDocument();
  });

  it('reports a ready deployment as allowed', async () => {
    renderPage(readiness());

    expect(await screen.findByText('allowed')).toBeInTheDocument();
  });

  it('does not claim readiness when the check itself could not run', async () => {
    get.mockRejectedValue(new Error('readiness endpoint unreachable'));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <MantineProvider env="test">
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <I18nProvider><ReadinessPage /></I18nProvider>
          </MemoryRouter>
        </QueryClientProvider>
      </MantineProvider>,
    );

    // A check that could not run is a blocker, not a pass. Swallowing the error
    // here would leave the page showing nothing at all — which reads as calm.
    expect(await screen.findByText(/readiness endpoint unreachable/i)).toBeInTheDocument();
    expect(screen.queryByText('allowed')).not.toBeInTheDocument();
  });
});

describe('Readiness localized findings', () => {
  it('explains missing backup evidence without claiming no backup exists', async () => {
    localStorage.setItem('nxs-anomaly.locale', 'ru-RU');
    renderPage(readiness({ production_ready: false, blockers: 1, checks: [{
      key: 'backup', code: 'backup_missing', title: 'A recent backup was reported',
      severity: 'blocker', detail: 'No backup report was received.', items: [],
    }] }));
    expect(await screen.findByText(/Это не означает, что резервных копий нет/)).toBeVisible();
    expect(screen.getByText(/только после успешного копирования/)).toBeVisible();
    expect(screen.getByText('No backup report was received.')).not.toBeVisible();
    await userEvent.click(screen.getByText('Диагностика сервера (оригинал)'));
    expect(screen.getByText('No backup report was received.')).toBeVisible();
    expect(screen.getByText('заблокирован')).toBeVisible();
  });

  it('preserves unknown findings and points to users and schedules', async () => {
    localStorage.setItem('nxs-anomaly.locale', 'ru-RU');
    renderPage(readiness({ production_ready: false, blockers: 2, checks: [
      { key: 'notification_targets', code: 'targets_unreachable', title: 'Recipients', severity: 'blocker', detail: 'Unreachable', items: ['Alice: no notification target or policy'] },
      { key: 'schedule_coverage', code: 'coverage_gaps', title: 'Coverage', severity: 'blocker', detail: 'Gap', items: ['Ops Weekly Rotation'] },
      { key: 'future', code: 'future_finding', title: 'Future check', severity: 'warning', detail: 'New server finding' },
    ] }));
    expect(await screen.findByText('New server finding')).toBeVisible();
    expect(screen.getByText('Alice: no notification target or policy')).toBeVisible();
    expect(screen.getByText('Ops Weekly Rotation')).toBeVisible();
    const links = screen.getAllByRole('link', {name:'Открыть настройки'});
    expect(links.map(link => link.getAttribute('href'))).toEqual(['/users', '/schedules']);
  });

  it('does not turn a failed backup check into a missing-backup finding', async () => {
    localStorage.setItem('nxs-anomaly.locale', 'ru-RU');
    renderPage(readiness({ production_ready: false, blockers: 1, checks: [{
      key: 'backup', code: 'check_failed', title: 'Backup', severity: 'blocker', detail: 'Database unavailable',
    }] }));
    expect(await screen.findByText('Не удалось выполнить проверку. Результат неизвестен.')).toBeVisible();
    expect(screen.queryByText(/Это не означает, что резервных копий нет/)).not.toBeInTheDocument();
  });
});
