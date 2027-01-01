import { MantineProvider } from '@mantine/core';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { expect, it } from 'vitest';
import { ServiceMap } from './ServiceMap';

const nodes = ['Store', 'API', 'Database', 'Search', 'Cache'].map((name) => ({
  id: name, name, incidents: name === 'API' ? ['inc1'] : [], integrations: ['int1'],
}));
const edges = [['Store', 'API'], ['API', 'Database'], ['Store', 'Database'], ['API', 'Cache'], ['Cache', 'API']]
  .map(([from, to]) => ({ from, to, source: 'configured' }));

function Graph({ locale = 'en' }) {
  const [selected, change] = useState<string | null>(null);
  return (
    <MantineProvider env="test">
      <ServiceMap nodes={nodes} edges={edges} locale={locale} selected={selected} onSelect={change} />
    </MantineProvider>
  );
}

it('lays out a cycle in one tier, follows both directions and isolates unrelated services', async () => {
  render(<Graph />);
  const user = userEvent.setup();
  const button = (name: string) => screen.getByRole('button', { name: new RegExp('^' + name) });
  expect(button('API').style.left).toBe(button('Cache').style.left);
  expect(parseInt(button('Store').style.left)).toBeLessThan(parseInt(button('API').style.left));
  expect(parseInt(button('Database').style.left)).toBeGreaterThan(parseInt(button('API').style.left));
  expect(screen.getByText('Cycle')).toBeInTheDocument();
  await user.click(button('API'));
  expect(button('API')).toHaveAttribute('aria-pressed', 'true');
  expect(button('Store')).toHaveAttribute('data-tone', 'down');
  expect(button('Cache')).toHaveAttribute('data-tone', 'cycle');
  expect(button('Database')).toHaveAttribute('data-tone', 'up');
  expect(button('Search')).toHaveAttribute('data-tone', 'other');
  expect(screen.getByText('Dependent services · 2')).toBeInTheDocument();
  await user.keyboard('{Escape}');
  expect(button('API')).toHaveAttribute('aria-pressed', 'false');
});

it('navigates to a service via search and exposes zoom controls in Russian', async () => {
  const user = userEvent.setup();
  render(<Graph locale="ru" />);
  await user.type(screen.getByRole('combobox', { name: 'Найти сервис' }), 'Data');
  await user.click(await screen.findByRole('option', { name: 'Database' }));
  expect(screen.getByRole('button', { name: /^Database/ })).toHaveAttribute('aria-pressed', 'true');
  expect(screen.getByText('Зависимые сервисы · 3')).toBeInTheDocument();
  await user.click(screen.getByLabelText('Увеличить'));
  expect(screen.getByText('130%')).toBeInTheDocument();
  await user.click(screen.getByLabelText('Вместить карту'));
  expect(screen.getByText('100%')).toBeInTheDocument();
});
