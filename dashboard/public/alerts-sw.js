// Shows alert messages while Homestead is closed (S569, ADR-071 section 5).
// It has no fetch handler, so it never touches the dashboard or the apps that
// share this address. The text is decided by the server; times are formatted
// here because only the device knows its time zone.
const WORDS = {
  up: 'is back up',
  down: 'is down',
  unreachable: 'cannot be reached from outside the home',
  attention: 'needs attention',
  fine: 'is fine again',
};

function notice(message) {
  if (message.test) {
    return { title: 'Homestead alerts work', body: 'This is the test you asked for.' };
  }
  const alerts = message.alerts || [];
  const line = (a) => `${a.title} ${WORDS[a.state] || a.state}`;
  const time = (a) => new Date(a.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  if (!alerts.length) {
    return { title: 'Homestead has an alert', body: 'Open Homestead to read it.' };
  }
  if (alerts.length === 1 && !message.more) {
    return { title: line(alerts[0]), body: `Since ${time(alerts[0])}` };
  }
  const lines = alerts.map((a) => `${line(a)}, ${time(a)}`);
  if (message.more) lines.push(`and ${message.more} more`);
  return { title: `${alerts.length + (message.more || 0)} alerts from Homestead`, body: lines.join('\n') };
}

self.addEventListener('push', (event) => {
  let message = {};
  try {
    message = event.data.json();
  } catch {
    // Browsers want a notice for every message, so an unreadable one shows too.
  }
  const { title, body } = notice(message);
  event.waitUntil(self.registration.showNotification(title, { body, icon: '/icons/homestead-192.png' }));
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  event.waitUntil(
    self.clients.matchAll({ type: 'window' }).then((open) => {
      const home = open.find((c) => new URL(c.url).pathname === '/');
      return home ? home.focus() : self.clients.openWindow('/');
    }),
  );
});
