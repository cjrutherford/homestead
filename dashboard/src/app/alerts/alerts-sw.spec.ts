import { readFileSync } from 'node:fs';

/** Runs the worker file with a fake worker scope and returns what it shows. */
async function shown(data: { json: () => unknown } | null): Promise<{ title: string; body: string }[]> {
  const notices: { title: string; body: string }[] = [];
  const handlers: Record<string, (event: unknown) => void> = {};
  const scope = {
    addEventListener: (name: string, handler: (event: unknown) => void) => (handlers[name] = handler),
    registration: { showNotification: async (title: string, o: { body: string }) => void notices.push({ title, body: o.body }) },
  };
  new Function('self', readFileSync('public/alerts-sw.js', 'utf8'))(scope);
  expect(Object.keys(handlers).sort()).toEqual(['notificationclick', 'push']); // no fetch handler
  let done: Promise<unknown> = Promise.resolve();
  handlers['push']({ data, waitUntil: (p: Promise<unknown>) => (done = p) });
  await done;
  return notices;
}

describe('alerts-sw.js (S569)', () => {
  const at = '2026-12-22T10:00:00Z';

  it('shows one alert, several, a test, and something for an unreadable message', async () => {
    const one = await shown({ json: () => ({ alerts: [{ title: 'Immich', state: 'down', at }] }) });
    expect(one[0].title).toBe('Immich is down');
    expect(one[0].body).toContain('Since ');

    const disk = await shown({ json: () => ({ alerts: [{ title: 'Disk space', state: 'attention', at }] }) });
    expect(disk[0].title).toBe('Disk space needs attention');

    const many = await shown({ json: () => ({ alerts: [{ title: 'Immich', state: 'up', at }, { title: 'Memos', state: 'unreachable', at }], more: 3 }) });
    expect(many[0].title).toBe('5 alerts from Homestead');
    expect(many[0].body).toContain('Memos cannot be reached from outside the home');
    expect(many[0].body).toContain('and 3 more');

    expect((await shown({ json: () => ({ test: true }) }))[0].title).toBe('Homestead alerts work');
    expect(await shown(null)).toHaveLength(1);
  });
});
