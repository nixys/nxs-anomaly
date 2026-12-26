import { expect, it } from 'vitest';
import { safeGraphURL } from './Grafana';
it('rejects unsafe and overlong dashboard targets', () => {
  for (const bad of [
    'javascript:alert(1)',
    '//example.org/d/a',
    'https://user:pass@g/d/a',
    'https://g/d/a\n',
    'https://a/' + 'x'.repeat(2048),
  ])
    expect(safeGraphURL(bad)).toBeUndefined();
  expect(safeGraphURL('https://g/d/uid/a?orgId=1')?.pathname).toBe('/d/uid/a');
});
