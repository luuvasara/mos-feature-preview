// MOS's own query call, with the signed-in admin's token.
async function run(args) {
  const res = await fetch('/api/v1/mos/plugins/query', {
    method: 'POST',
    headers: { Authorization: `Bearer ${localStorage.getItem('authToken')}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ command: 'mos-feature-preview', args, timeout: 60, parse_json: false }),
  });
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || res.statusText);
  if (data.timed_out) throw new Error('No answer within 60 seconds. Look at the page again in a minute.');
  if (data.success === false) throw new Error(String(data.output || 'The program failed.').slice(0, 800));
  return String(data.output ?? '');
}

export const status = async () => JSON.parse(await run(['status']));
export const report = () => run(['report']);
export const choose = (level, confirm) => run(['set', String(level), ...(confirm ? ['confirm'] : [])]);
