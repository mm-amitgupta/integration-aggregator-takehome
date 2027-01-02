// Load test of the token-retrieval path: GET /{p}/{u} (202) then poll
// /requests/{id} until done. token_e2e = caller-observed time to token.
import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Trend } from 'k6/metrics';

const API = __ENV.API || 'http://localhost:8080';
const PROVIDER = __ENV.PROVIDER || 'mock';
const USER = __ENV.USER_ID || 'smoke-user';
const POLL_MS = Number(__ENV.POLL_MS || 50);
const TIMEOUT_MS = Number(__ENV.TIMEOUT_MS || 10000);

const e2e = new Trend('token_e2e', true);
const failed = new Counter('token_failed');

export const options = {
  summaryTrendStats: ['avg', 'min', 'med', 'p(95)', 'p(99)', 'max'],
  thresholds: {
    checks: ['rate>0.95'],
    'http_req_duration{name:enqueue}': ['p(95)<10000'],
    token_e2e: ['p(95)<10000'],
  },
};

export default function () {
  const start = Date.now();
  const res = http.get(`${API}/${PROVIDER}/${USER}`, { tags: { name: 'enqueue' } });
  if (!check(res, { 'enqueue is 202': (r) => r.status === 202 })) {
    failed.add(1);
    return;
  }
  const location = res.headers['Location'];
  while (Date.now() - start < TIMEOUT_MS) {
    const poll = http.get(`${API}${location}`, { tags: { name: 'poll' } });
    if (poll.status === 200) {
      if (check(poll, { 'request done': (r) => r.json('status') === 'done' })) {
        e2e.add(Date.now() - start);
      } else {
        failed.add(1);
      }
      return;
    }
    if (poll.status !== 202) {
      check(poll, { 'poll is 200/202': () => false });
      failed.add(1);
      return;
    }
    sleep(POLL_MS / 1000);
  }
  check(null, { 'finished before timeout': () => false });
  failed.add(1);
}

export function handleSummary(data) {
  const e = data.metrics.token_e2e ? data.metrics.token_e2e.values : {};
  const line = `vus=${__ENV.VUS} token_e2e med=${(e.med || 0).toFixed(1)}ms p95=${(e['p(95)'] || 0).toFixed(1)}ms\n`;
  return { [__ENV.SUMMARY_OUT || 'summary.json']: JSON.stringify(data, null, 2), stdout: line };
}
