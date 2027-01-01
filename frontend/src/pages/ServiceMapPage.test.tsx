import { MantineProvider } from '@mantine/core';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { beforeEach, expect, it, vi } from 'vitest';
import ServiceMapPage from './ServiceMapPage';

const get = vi.fn();
const post = vi.fn();
let respond = true;
vi.mock('../api/client', () => ({
  api: { get: (...args: unknown[]) => get(...args), post: (...args: unknown[]) => post(...args) },
  ApiError: class ApiError extends Error {},
}));
vi.mock('../auth/AuthProvider', () => ({
  useOptionalAuth: () => ({ identity: { id: 'alice', kind: 'user', permissions: { read: true, respond } } }),
}));

function page(status = 'suggested') {
  const snapshot = {
    nodes: [
      { id: 'cart', name: 'cart', incidents: ['one'], integrations: ['int1'] },
      { id: 'db', name: 'db', incidents: ['two'], integrations: [] },
    ],
    edges: [{ from: 'cart', to: 'db', source: 'configured' }],
    incidents: [
      { id: 'one', title: 'Checkout errors', services: ['cart'] },
      { id: 'two', title: 'Replica down', services: ['db'] },
    ],
    clusters: [['one', 'two']],
    relations: [{ from: 'one', to: 'two', status, token: 'revision-token', score: 61, seconds: 37, basis: ['direct', 'time'], upstream: 'two' }],
  };
  get.mockImplementation(async (path: string) => {
    if (path === '/api/v1/incidents') return snapshot;
    if (path === '/api/v1/integrations') return { items: [{ id: 'int1', name: 'Shop integration' }] };
    return { items: [{ id: 'ops', name: 'Ops' }] };
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<MantineProvider env="test"><QueryClientProvider client={client}>
    <MemoryRouter initialEntries={['/service-map?team_id=ops']}><ServiceMapPage /></MemoryRouter>
  </QueryClientProvider></MantineProvider>);
}

beforeEach(() => {
  vi.clearAllMocks();
  respond = true;
  post.mockResolvedValue({ ok: true });
});

it('shows service dependencies and sends the displayed correlation token', async () => {
  page();
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: /cart/i }));
  expect(get).toHaveBeenCalledWith('/api/v1/incidents', { team_id: 'ops', map: true }, expect.any(AbortSignal));
  expect(await screen.findByRole('link', { name: 'Shop integration' })).toHaveAttribute('href', '/integrations/int1');
  expect(screen.getByText('Direct dependency')).toBeInTheDocument();
  expect(screen.getByText('Potential upstream issue')).toBeInTheDocument();
  expect(screen.getByText('61 / 100 points')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Link incidents' }));
  await waitFor(() => expect(post).toHaveBeenCalledWith('/api/v1/incidents', {
    team_id: 'ops', id: 'one', related_id: 'two', action: 'correlation_accept', token: 'revision-token', comment: '',
  }));
});

it.each([
  ['suggested', 'Reject', 'correlation_reject'],
  ['accepted', 'Unlink', 'correlation_unlink'],
  ['rejected', 'Undo rejection', 'correlation_unlink'],
])('requires a reason to change a %s relation', async (status, button, action) => {
  page(status);
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: button }));
  expect(screen.getByRole('button', { name: button })).toBeDisabled();
  await user.type(screen.getByLabelText('Reason for rejecting or undoing'), 'misclassified');
  await user.click(screen.getByRole('button', { name: button }));
  await waitFor(() => expect(post).toHaveBeenCalledWith('/api/v1/incidents', expect.objectContaining({ action, comment: 'misclassified' })));
});

it('shows correlations to read-only team members without edit actions', async () => {
  respond = false;
  page();
  expect(await screen.findByText('Direct dependency')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Link incidents' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Reject' })).toBeNull();
});
