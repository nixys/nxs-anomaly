import { MantineProvider } from '@mantine/core';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { AlertTimeZone, useAlertTimeZone, useDisplayFormats } from './AlertTimeZone';
import { useI18n } from '../i18n/I18nProvider';

let id = 'alice';
vi.mock('../auth/AuthProvider', () => ({
  useOptionalAuth: () => ({ identity: { id, kind: 'user' } }),
}));

function Clock() {
  const fmt = useDisplayFormats();
  return <output>{fmt.timeZone} {fmt.dateTime('2026-01-01T22:00:00Z')}</output>;
}

function Page() {
  const { formats, picker } = useAlertTimeZone();
  const { timeZone } = useI18n();
  return <MantineProvider>
    {picker}
    <span data-testid="profile">{timeZone}</span>
    <AlertTimeZone formats={formats}><Clock /></AlertTimeZone>
  </MantineProvider>;
}

it('persists alert display per person and restores the profile zone', async () => {
  const user = userEvent.setup();
  const view = render(<Page />);
  const original = screen.getByRole('status').textContent;
  const profile = screen.getByTestId('profile').textContent;
  const target = profile === 'Asia/Novosibirsk' ? 'Europe/Moscow' : 'Asia/Novosibirsk';
  const input = screen.getByLabelText(/Alert time zone|Часовой пояс алертов/, { selector: 'input' });
  await user.click(input);
  await user.clear(input);
  await user.type(input, target);
  await user.click(await screen.findByText(target));
  const updated = screen.getByRole('status').textContent;
  expect(updated).toContain(target);
  expect(screen.getByTestId('profile').textContent).toBe(profile);
  view.unmount();
  id = 'bob';
  const next = render(<Page />);
  expect(screen.getByRole('status').textContent).toBe(original);
  id = 'alice';
  next.rerender(<Page />);
  expect(screen.getByRole('status').textContent).toBe(updated);
  await user.click(screen.getByLabelText(/Alert time zone|Часовой пояс алертов/, { selector: 'input' }));
  await user.click(await screen.findByText(/Default ·|По умолчанию ·/));
  expect(screen.getByRole('status').textContent).toBe(original);
});
