import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate, Trend } from 'k6/metrics';

const flowDuration = new Trend('token_flow_duration', true);
const flowSuccess = new Rate('token_flow_success');
const baseURL = (__ENV.BASE_URL || 'http://127.0.0.1:18082').replace(/\/$/, '');
const provider = __ENV.PROVIDER || 'integration-test';
const user = __ENV.USER || 'test-user';

export const options = {
  thresholds: {
    token_flow_success: ['rate>0.99'],
  },
};

export default function () {
  const startedAt = Date.now();
  const enqueue = http.get(`${baseURL}/${provider}/${user}`);
  const accepted = check(enqueue, {
    'token request is accepted': (response) => response.status === 202,
  });
  if (!accepted) {
    flowSuccess.add(false);
    return;
  }

  const requestID = enqueue.json('request_id');
  const location = enqueue.headers.Location;
  if (!requestID || !location) {
    flowSuccess.add(false);
    return;
  }

  for (let attempt = 0; attempt < 150; attempt += 1) {
    const poll = http.get(`${baseURL}${location}`);
    if (poll.status !== 200 && poll.status !== 202) {
      flowSuccess.add(false);
      return;
    }

    const status = poll.json('status');
    if (status === 'pending') {
      sleep(0.1);
      continue;
    }
    if (status !== 'completed') {
      flowSuccess.add(false);
      return;
    }

    const accessToken = poll.json('result.access_token');
    const complete = check(poll, {
      'completed request contains an access token': () => typeof accessToken === 'string' && accessToken.length > 0,
    });
    flowSuccess.add(complete);
    if (complete) {
      flowDuration.add(Date.now() - startedAt);
    }
    return;
  }

  flowSuccess.add(false);
}

// Export the same aggregated metrics shown in k6's terminal summary. The
// Makefile supplies SUMMARY_PATH for each concurrency level.
export function handleSummary(data) {
  const success = data.metrics.token_flow_success.values;
  const passes = success.passes || 0;
  const attempts = passes + (success.fails || 0);
  const rate = attempts > 0 ? passes / attempts : 0;
  const outputs = {
    stdout: `token_flow_success: ${(rate * 100).toFixed(2)}% (${passes}/${attempts})\n`,
  };
  if (__ENV.SUMMARY_PATH) {
    outputs[__ENV.SUMMARY_PATH] = JSON.stringify(data);
  }
  return outputs;
}
