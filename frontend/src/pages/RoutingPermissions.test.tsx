import { MantineProvider } from '@mantine/core';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SetupPage } from './SetupPage';
import { IntegrationDetailPage } from './IntegrationDetailPage';

const get = vi.fn();
const post = vi.fn();
let role = 'editor';
vi.mock('../api/client', () => ({
  api: { get: (...args: unknown[]) => get(...args), post: (...args: unknown[]) => post(...args) },
  ApiError: class ApiError extends Error {},
}));
vi.mock('@mantine/notifications', () => ({ notifications: { show: vi.fn() } }));
vi.mock('../auth/AuthProvider', () => ({
  useOptionalAuth: () => ({ identity: { role, permissions: {
    read: true, respond: role !== 'viewer', edit: role === 'admin' || role === 'editor', admin: role === 'admin',
  } } }),
}));

const integration = { id: 'i1', name: 'Test integration', key: 'key_test', type: 'webhook', routes: [], templates: {} };

function renderPage(path: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<MantineProvider env="test"><QueryClientProvider client={client}>
    <MemoryRouter initialEntries={[path]}><Routes>
      <Route path="/setup" element={<SetupPage />} />
      <Route path="/integrations/:id" element={<IntegrationDetailPage />} />
    </Routes></MemoryRouter>
  </QueryClientProvider></MantineProvider>);
}

beforeEach(() => {
  vi.clearAllMocks();
  get.mockImplementation((path: string) => {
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
