import http from 'k6/http';
import { sleep } from 'k6';

export const options = { vus: 1, duration: '10m', dns: { ttl: '1s' } };

export default function () {
  http.get('http://api:8000/orders');
  sleep(0.1);
}
