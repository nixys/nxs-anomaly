import { MantineProvider } from '@mantine/core';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';
import { IncidentPanel } from './IncidentPanel';

const post = vi.fn();
const get = vi.fn().mockResolvedValue({ items: [] });
vi.mock('../api/client', () => ({
  api: { get: (...args: unknown[]) => get(...args), post: (...args: unknown[]) => post(...args) },
}));
vi.mock('../auth/AuthProvider', () => ({ useOptionalAuth: () => null }));

it('creates a draft for the selected episode and team', async () => {
  const user = userEvent.setup();
  post.mockResolvedValue({});
  render(
    <MantineProvider env="test">
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <IncidentPanel team="ops" episode={{ group_id: 'g1', episode_id: 'e1' }} />
        </MemoryRouter>
      </QueryClientProvider>
    </MantineProvider>
  );
  await user.type(screen.getByLabelText(/Incident title|Название инцидента/), 'Checkout');
  await user.click(screen.getByRole('button', { name: /Create draft|Создать черновик/ }));
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/v1/incidents',
      expect.objectContaining({
        action: 'create',
        team_id: 'ops',
        title: 'Checkout',
        group_id: 'g1',
        episode_id: 'e1',
      })
    )
  );
});

it('shows both outcomes but only accepts a match at the displayed revision', async () => {
  const user = userEvent.setup();
  const items = [{ id: 'inc1', title: 'Checkout', status: 'draft', revision: 3, team_id: 'ops',
    episodes: [{ group_id: 'g1', episode_id: 'e1', service: 'api' }], events: [], participants: [] }];
  get.mockImplementation(async (_, query) => query.pairs ? {
    items, pair_version: 'pair-v1', pairs: [
      { group_id: 'g2', episode_id: 'e2', service: 'db', severity: 'critical', seconds: 42, basis: 'dependency' },
      { group_id: 'g3', episode_id: 'e3', service: 'api', severity: 'warning', seconds: 19, basis: 'conflict' },
    ],
  } : { items });
  post.mockClear().mockResolvedValue({});
  render(
    <MantineProvider env="test">
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter><IncidentPanel team="ops" /></MemoryRouter>
      </QueryClientProvider>
    </MantineProvider>
  );
  await user.click(screen.getByRole('combobox', { name: /Team incidents|Инциденты команды/ }));
  await user.click(await screen.findByText(/Checkout.*inc1/));
  await user.click(screen.getByRole('button', { name: /Compare episodes|Сравнить эпизоды/ }));
  expect(await screen.findByText(/2 → 1/)).toBeInTheDocument();
  expect(screen.getByText(/2 → 2/)).toBeInTheDocument();
  expect(post).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: /Attach episode|Прикрепить эпизод/ }));
  expect(post).toHaveBeenCalledWith('/api/v1/incidents', expect.objectContaining({
    action: 'pair_accept', pair_version: 'pair-v1', id: 'inc1', revision: 3, group_id: 'g2', episode_id: 'e2',
  }));
});
