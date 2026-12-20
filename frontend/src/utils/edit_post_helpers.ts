export const EDIT_WINDOW_MS = 5 * 60_000;
export const MIN_ACCOUNT_AGE_MS = 7 * 24 * 60 * 60_000;

const DAY_MS = 24 * 60 * 60_000;

const unconfirmedEditUris = new Set<string>();

export function markEditUnconfirmed(uri: string): void {
    if (uri) {
        unconfirmedEditUris.add(uri);
    }
}

export function isEditUnconfirmed(uri: string): boolean {
    return Boolean(uri && unconfirmedEditUris.has(uri));
}

export function clearUnconfirmedEdits(): void {
    unconfirmedEditUris.clear();
}

export function getEditTimeRemaining(
    indexedAt: string | undefined,
    now: number = Date.now(),
): number {
    if (!indexedAt) return 0;
    const postedAt = new Date(indexedAt).getTime();
    if (Number.isNaN(postedAt)) return 0;
    return Math.max(0, postedAt + EDIT_WINDOW_MS - now);
}

export function formatTimeRemaining(ms: number): string {
    const totalSeconds = Math.max(0, Math.ceil(ms / 1000));
    const minutes = Math.floor(totalSeconds / 60);
    const seconds = totalSeconds % 60;
    return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

export type AccountEditEligibility =
    | { eligible: true }
    | { eligible: false; daysLeft: number };

export function getAccountEditEligibility(
    accountCreatedAt: string | undefined,
    now: number = Date.now(),
): AccountEditEligibility {
    if (!accountCreatedAt) return { eligible: true };
    const createdAt = new Date(accountCreatedAt).getTime();
    if (Number.isNaN(createdAt)) return { eligible: true };
    const remaining = createdAt + MIN_ACCOUNT_AGE_MS - now;
    if (remaining <= 0) return { eligible: true };
    return { eligible: false, daysLeft: Math.ceil(remaining / DAY_MS) };
}

export function areStringArraysEqual(
    a: readonly string[] | null | undefined,
    b: readonly string[] | null | undefined,
): boolean {
    const left = a ?? [];
    const right = b ?? [];
    if (left.length !== right.length) return false;
    for (let i = 0; i < left.length; i++) {
        if (left[i] !== right[i]) return false;
    }
    return true;
}

export function resolveEditedLangs(
    initialLangs: readonly string[],
    initialSelectedLang: string,
    currentSelectedLang: string,
): string[] {
    if (currentSelectedLang === initialSelectedLang) {
        return [...initialLangs];
    }
    const trimmed = currentSelectedLang.trim();
    return trimmed ? [trimmed] : [];
}
