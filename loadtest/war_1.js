import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter } from 'k6/metrics';

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const TICKET_QUOTA = 50;

// Custom metrics terpisah untuk tiap kategori hasil
const created201 = new Counter('booking_created_201');
const soldOut422 = new Counter('booking_sold_out_422');
const tooMany429 = new Counter('booking_too_many_429');
const serverError500 = new Counter('booking_server_error_500');
const connRefused0 = new Counter('booking_conn_refused_0');       // Error TCP/Socket (status === 0)
const unexpectedHttp = new Counter('booking_unexpected_http');   // Status HTTP lain (> 0) selain 201/422/429/5xx

export const options = {
    setupTimeout: '60s',
    scenarios: {
        war_ticket_ramping: {
            executor: 'ramping-vus',
            startVUs: 0,
            stages: [
                { duration: '2s', target: 200 },  // Tahap 1: naik bertahap ke 200 VU
                { duration: '3s', target: 500 },  // Tahap 2: naik ke 500 VU
                { duration: '3s', target: 1000 }, // Tahap 3: puncak 1000 VU
                { duration: '2s', target: 0 },    // Ramp-down
            ],
            gracefulRampDown: '5s',
        },
    },
    thresholds: {
        booking_created_201: [`count == ${TICKET_QUOTA}`],
        booking_server_error_500: ['count == 0'],
        booking_conn_refused_0: ['count == 0'],
        booking_unexpected_http: ['count == 0'],
    },
};

export function setup() {
    if (__ENV.TICKET_CATEGORY_ID && __ENV.AUTH_TOKEN) {
        return {
            categoryId: __ENV.TICKET_CATEGORY_ID,
            token: __ENV.AUTH_TOKEN,
            runSuffix: Date.now(),
        };
    }

    const runSuffix = Date.now();
    const jsonHeaders = { 'Content-Type': 'application/json' };

    // 1. Register ADMIN user
    const adminEmail = `admin-war-${runSuffix}@example.com`;
    const adminRes = http.post(
        `${BASE_URL}/api/v1/auth/register`,
        JSON.stringify({
            email: adminEmail,
            password: 'Password123!',
            full_name: 'LoadTest Admin',
            role: 'ADMIN',
        }),
        { headers: jsonHeaders }
    );
    if (adminRes.status !== 201) {
        throw new Error(`Failed to register admin: ${adminRes.status} ${adminRes.body}`);
    }
    const adminToken = adminRes.json('data.access_token');
    const adminHeaders = {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${adminToken}`,
    };

    // 2. Create Venue
    const venueRes = http.post(
        `${BASE_URL}/api/v1/venues`,
        JSON.stringify({
            name: `GBK LoadTest ${runSuffix}`,
            address: 'Jl. Pintu Satu Senayan',
            city: 'Jakarta',
            capacity: 80000,
        }),
        { headers: adminHeaders }
    );
    if (venueRes.status !== 201) {
        throw new Error(`Failed to create venue: ${venueRes.status} ${venueRes.body}`);
    }
    const venueId = venueRes.json('data.id');

    // 3. Create Event with exact 50-ticket category
    const start = new Date(Date.now() + 24 * 3600 * 1000).toISOString();
    const end = new Date(Date.now() + 28 * 3600 * 1000).toISOString();
    const eventRes = http.post(
        `${BASE_URL}/api/v1/events`,
        JSON.stringify({
            venue_id: venueId,
            title: `War Ticket Concert ${runSuffix}`,
            start_time: start,
            end_time: end,
            categories: [
                {
                    name: 'VIP War',
                    price: 1500000,
                    total_quantity: TICKET_QUOTA,
                },
            ],
        }),
        { headers: adminHeaders }
    );
    if (eventRes.status !== 201) {
        throw new Error(`Failed to create event: ${eventRes.status} ${eventRes.body}`);
    }
    const eventId = eventRes.json('data.event.id');
    const categoryId = eventRes.json('data.categories.0.id');

    // 4. Publish Event
    const publishRes = http.post(
        `${BASE_URL}/api/v1/events/${eventId}/publish`,
        null,
        { headers: adminHeaders }
    );
    if (publishRes.status !== 200) {
        throw new Error(`Failed to publish event: ${publishRes.status} ${publishRes.body}`);
    }

    // 5. Register CUSTOMER user
    const customerEmail = `customer-war-${runSuffix}@example.com`;
    const customerRes = http.post(
        `${BASE_URL}/api/v1/auth/register`,
        JSON.stringify({
            email: customerEmail,
            password: 'Password123!',
            full_name: 'LoadTest Customer',
        }),
        { headers: jsonHeaders }
    );
    if (customerRes.status !== 201) {
        throw new Error(`Failed to register customer: ${customerRes.status} ${customerRes.body}`);
    }
    const customerToken = customerRes.json('data.access_token');

    return {
        categoryId: categoryId,
        token: customerToken,
        runSuffix: runSuffix,
    };
}

export default function (data) {
    const idempotencyKey = `war-${data.runSuffix || 'manual'}-vu${__VU}-it${__ITER}`;
    const simulatedIP = `10.${Math.floor(__VU / 65025) % 255}.${Math.floor(__VU / 255) % 255}.${(__VU % 254) + 1}`;

    const res = http.post(
        `${BASE_URL}/api/v1/bookings`,
        JSON.stringify({
            ticket_category_id: data.categoryId,
            quantity: 1,
        }),
        {
            headers: {
                'Content-Type': 'application/json',
                Authorization: `Bearer ${data.token}`,
                'X-Idempotency-Key': idempotencyKey,
                'X-Forwarded-For': simulatedIP,
            },
        }
    );

    if (res.status === 0) {
        connRefused0.add(1);
        if (__VU <= 10) {
            console.log(`VU ${__VU} (iter ${__ITER}) connection/socket error (status 0): ${res.error}`);
        }
    } else if (res.status === 201) {
        created201.add(1);
    } else if (res.status === 422) {
        soldOut422.add(1);
    } else if (res.status === 429) {
        tooMany429.add(1);
        unexpectedHttp.add(1);
        if (__VU <= 10) {
            console.log(`VU ${__VU} got 429 | Retry-After: ${res.headers['Retry-After'] || '-'} | body: ${res.body}`);
        }
    } else if (res.status >= 500) {
        serverError500.add(1);
        if (__VU <= 10) {
            console.log(`VU ${__VU} got ${res.status} | body: ${res.body}`);
        }
    } else {
        unexpectedHttp.add(1);
        if (__VU <= 10) {
            console.log(`VU ${__VU} unexpected HTTP ${res.status} | body: ${res.body}`);
        }
    }

    check(res, {
        'connected (status != 0)': (r) => r.status !== 0,
        'no 5xx server error': (r) => r.status > 0 && r.status < 500,
        'expected 201 Created or 422 Sold Out': (r) => r.status === 201 || r.status === 422,
    });

    // Jeda singkat agar VU di ramping-vus tidak melakukan tight-loop tanpa henti
    sleep(0.2);
}