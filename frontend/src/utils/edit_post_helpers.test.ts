import test from 'node:test';
import assert from 'node:assert/strict';

import {
    EDIT_WINDOW_MS,
    MIN_ACCOUNT_AGE_MS,
    areStringArraysEqual,
    clearUnconfirmedEdits,
    formatTimeRemaining,
    getAccountEditEligibility,
    getEditTimeRemaining,
    isEditUnconfirmed,
    markEditUnconfirmed,
    resolveEditedLangs,
} from './edit_post_helpers.js';

test('getEditTimeRemaining calculates remaining milliseconds within 5-minute window', () => {
    const base = Date.parse('2026-12-20T12:00:00.000Z');
    assert.equal(getEditTimeRemaining('2026-12-20T12:00:00.000Z', base), EDIT_WINDOW_MS);
    assert.equal(getEditTimeRemaining('2026-12-20T12:00:00.000Z', base + 90_000), EDIT_WINDOW_MS - 90_000);
    assert.equal(getEditTimeRemaining('2026-12-20T12:00:00.000Z', base + EDIT_WINDOW_MS), 0);
    assert.equal(getEditTimeRemaining('2026-12-20T12:00:00.000Z', base + EDIT_WINDOW_MS + 10_000), 0);
    assert.equal(getEditTimeRemaining('', base), 0);
    assert.equal(getEditTimeRemaining('not-a-date', base), 0);
});

test('formatTimeRemaining rounds up to avoid premature 0:00', () => {
    assert.equal(formatTimeRemaining(0), '0:00');
    assert.equal(formatTimeRemaining(-500), '0:00');
    assert.equal(formatTimeRemaining(1), '0:01');
    assert.equal(formatTimeRemaining(1000), '0:01');
    assert.equal(formatTimeRemaining(61_001), '1:02');
    assert.equal(formatTimeRemaining(5 * 60_000), '5:00');
});

test('getAccountEditEligibility enforces 7-day account age when known', () => {
    const now = Date.parse('2026-12-20T12:00:00.000Z');
    assert.deepEqual(getAccountEditEligibility(undefined, now), { eligible: true });
    assert.deepEqual(getAccountEditEligibility('invalid', now), { eligible: true });

    const eightDaysAgo = new Date(now - MIN_ACCOUNT_AGE_MS - 24 * 60 * 60_000).toISOString();
    assert.deepEqual(getAccountEditEligibility(eightDaysAgo, now), { eligible: true });

    const twoDaysAgo = new Date(now - 2 * 24 * 60 * 60_000).toISOString();
    assert.deepEqual(getAccountEditEligibility(twoDaysAgo, now), { eligible: false, daysLeft: 5 });

    const sixDaysAgo = new Date(now - 6 * 24 * 60 * 60_000 - 12 * 60 * 60_000).toISOString();
    assert.deepEqual(getAccountEditEligibility(sixDaysAgo, now), { eligible: false, daysLeft: 1 });
});

test('unconfirmed edit tracking marks and queries URIs', () => {
    clearUnconfirmedEdits();
    const uri = 'at://did:plc:me/app.bsky.feed.post/abc';
    assert.equal(isEditUnconfirmed(uri), false);
    markEditUnconfirmed(uri);
    assert.equal(isEditUnconfirmed(uri), true);
    clearUnconfirmedEdits();
    assert.equal(isEditUnconfirmed(uri), false);
});

test('resolveEditedLangs preserves multi-lang array when select did not change', () => {
    assert.deepEqual(resolveEditedLangs(['pt', 'en'], 'pt', 'pt'), ['pt', 'en']);
    assert.deepEqual(resolveEditedLangs(['pt', 'en'], 'pt', 'es'), ['es']);
    assert.deepEqual(resolveEditedLangs(['pt'], 'pt', ''), []);
    assert.deepEqual(resolveEditedLangs([], '', 'en'), ['en']);
});

test('areStringArraysEqual compares arrays accurately', () => {
    assert.equal(areStringArraysEqual(['a', 'b'], ['a', 'b']), true);
    assert.equal(areStringArraysEqual(['a'], ['a', 'b']), false);
    assert.equal(areStringArraysEqual(undefined, []), true);
    assert.equal(areStringArraysEqual(['a'], ['b']), false);
});
