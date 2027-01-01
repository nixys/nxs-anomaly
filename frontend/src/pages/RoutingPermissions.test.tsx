import { MantineProvider } from '@mantine/core';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { Handover } from './Handover';
import { SetupPage } from './SetupPage';
import { IntegrationDetailPage } from './IntegrationDetailPage';

const get = vi.fn();
const put = vi.fn();
const post = vi.fn();
let role = 'editor';
vi.mock('../api/client', () => ({
  api: { put: (...args: unknown[]) => put(...args), get: (...args: unknown[]) => get(...args), post: (...args: unknown[]) => post(...args) },
  ApiError: class ApiError extends Error {},
}));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('../auth/AuthProvider', () => ({
  useOptionalAuth: () => ({ identity: { kind: 'user', role, permissions: {
    read: true, respond: role !== 'viewer', edit: role === 'admin' || role === 'editor', admin: role === 'admin',
  } } }),
}));

const integration = { id: 'i1', name: 'Test integration', key: 'key_test', type: 'webhook', routes: [], templates: {} };

function renderPage(path: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<MantineProvider env="test"><QueryClientProvider client={client}>
    <MemoryRouter initialEntries={[path]}><Routes>
      <Route path="/alerts" element={<Handover />} />
      <Route path="/setup" element={<SetupPage />} />
      <Route path="/integrations/:id" element={<IntegrationDetailPage />} />
    </Routes></MemoryRouter>
  </QueryClientProvider></MantineProvider>);
}

beforeEach(() => {
  vi.clearAllMocks();
  get.mockImplementation((path: string) => {
    if (path === '/api/v1/teams') return Promise.resolve({ items: [{ id: 'ops', name: 'Ops' }], total: 1 });
    if (path === '/api/v1/integrations/i1') return Promise.resolve(integration);
    if (path === '/api/v1/integrations') return Promise.resolve({ items: [integration], total: 1 });
    if (path === '/api/v1/readiness') return Promise.resolve({ checks: [], blockers: 0 });
    return Promise.resolve({ items: [], total: 0 });
  });
  post.mockResolvedValue({ route: { name: 'default' } });
});

describe('routing permissions match the administrative API', () => {
  it.each(['viewer', 'responder', 'editor', 'admin'])('setup controls for %s', async (value) => {
    role = value;
    renderPage('/setup');
    await userEvent.click(screen.getByPlaceholderText('Pick an integration'));
    await userEvent.click(await screen.findByRole('option', { name: 'Test integration' }));
    await waitFor(() => expect(get).toHaveBeenCalledWith('/api/v1/integrations/i1', undefined, expect.any(AbortSignal)));
    const dryRun = screen.getByRole('button', { name: 'Dry run' });
    if (role === 'admin') {
      await waitFor(() => expect(dryRun).toBeEnabled());
      await userEvent.click(dryRun);
      await waitFor(() => expect(post).toHaveBeenCalledWith('/api/v1/routes/debug/key_test', expect.any(Object)));
    } else {
      expect(dryRun).toBeDisabled();
      await userEvent.click(dryRun);
      expect(post).not.toHaveBeenCalled();
    }
    const realTest = screen.getByRole('button', { name: 'Send a real test alert' });
    if (role === 'admin' || role === 'editor') await waitFor(() => expect(realTest).toBeEnabled());
    else expect(realTest).toBeDisabled();
  });

  it.each(['editor', 'admin'])('integration debugger for %s', async (value) => {
    role = value;
    renderPage('/integrations/i1');
    await userEvent.click(await screen.findByRole('tab', { name: /debug/i }));
    const evaluate = screen.getByRole('button', { name: /evaluate/i });
    if (role === 'admin') {
      await userEvent.click(evaluate);
      await waitFor(() => expect(post).toHaveBeenCalledWith('/api/v1/routes/debug/key_test', expect.any(Object)));
    } else {
      expect(evaluate).toBeDisabled();
      await userEvent.click(evaluate);
      expect(post).not.toHaveBeenCalled();
    }
  });
});

it('saves direct dependencies in the integration service card', async () => {
  role = 'editor';
  put.mockResolvedValue(integration);
  renderPage('/integrations/i1');
  await userEvent.click(await screen.findByRole('checkbox', { name: 'Technical service' }));
  await userEvent.type(screen.getByRole('combobox', { name: 'Depends on' }), 'PostgreSQL{Enter}Redis{Enter}');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(put).toHaveBeenCalledWith('/api/v1/integrations/i1', expect.objectContaining({
    technical_service: expect.objectContaining({ depends_on: ['PostgreSQL', 'Redis'] }),
  })));
});

describe('handover ownership', () => {
  it('lets an editor assign a team to an existing integration', async () => {
    role = 'editor';
    put.mockResolvedValue({ ...integration, team_id: 'ops' });
    renderPage('/integrations/i1');
    await userEvent.click(await screen.findByPlaceholderText('No team'));
    await userEvent.click(await screen.findByRole('option', { name: 'Ops' }));
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(put).toHaveBeenCalledWith('/api/v1/integrations/i1', expect.objectContaining({ team_id: 'ops' })));
  });

  it('keeps aggregates read-only and warns about a team without sources', async () => {
    role = 'admin';
    get.mockImplementation((path: string, params) => Promise.resolve(path === '/api/v1/handovers' ? {
      integrations: 0, alerts: 0, rows: [], history: [], closed: 0, carried: 0, no_ack: 0, critical: 0,
      overview: params.scope === 'all' ? [{ team_id: 'ops', name: 'Ops', integrations: 0, alerts: 0, open: 0 }] : undefined,
    } : { items: [], total: 0 }));
    renderPage('/alerts');
    await userEvent.click(screen.getByRole('button', { name: 'Shift handover' }));
    await screen.findByText('Administrator overview');
    expect(screen.queryByText('Save handover')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Ops' }));
    await screen.findByText(/This team has no integrations/);
    expect(screen.getByText('Save handover')).toBeEnabled();
    await userEvent.click(screen.getByDisplayValue('One team'));
    await userEvent.click(await screen.findByRole('option', { name: 'No team' }));
    await waitFor(() => expect(get).toHaveBeenCalledWith('/api/v1/handovers', expect.objectContaining({ scope: 'unassigned' }), expect.any(AbortSignal)));
    expect(screen.queryByText('Save handover')).toBeNull();
    expect(screen.queryByText(/This team has no integrations/)).toBeNull();
  });
});

describe('saved route comparison', () => {
  it('uses the integration ID, displays the changed channel and hides stale results', async () => {
    role = 'admin';
    post.mockResolvedValue({
      versions: { teams: 'snapshot' },
      samples: [{
        at: '2026-10-25T01:00:00Z', changed: true,
        current: [{ at: '2026-10-25T01:00:00Z', code: 'channel_selected', channel: 'log' }],
        candidate: [{ at: '2026-10-25T01:00:00Z', code: 'simulated_failure', channel: 'log' }],
      }],
    });
    renderPage('/integrations/i1');
    await userEvent.click(await screen.findByRole('tab', { name: /debug/i }));
    const fail = screen.getByRole('checkbox', { name: /simulate failure/i });
    await userEvent.click(fail);
    await userEvent.click(screen.getByRole('button', { name: 'Compare' }));
    expect(await screen.findByText(/simulated_failure/)).toBeInTheDocument();
    expect(screen.getByText('Samples with planned notifications · 1 / 1')).toBeInTheDocument();
    expect(screen.getByText('Samples with planned notifications · 0 / 1')).toBeInTheDocument();
    expect(post).toHaveBeenCalledWith('/api/v1/routes/simulate/i1', expect.objectContaining({ fail_first: true }));
    await userEvent.click(fail);
    expect(screen.queryByText(/simulated_failure/)).toBeNull();
  });
});
