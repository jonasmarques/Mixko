import { formatPostDate } from './format';
import { state } from '../config/state';
import { i18n } from './i18n';

let windowFocused = true;
let focusTrackingBound = false;
let politeAnnounceTimer: number | null = null;
let assertiveAnnounceTimer: number | null = null;

function clearQueuedAnnouncements(): void {
  if (typeof window === 'undefined') return;
  if (politeAnnounceTimer !== null) {
    window.clearTimeout(politeAnnounceTimer);
    politeAnnounceTimer = null;
  }
  if (assertiveAnnounceTimer !== null) {
    window.clearTimeout(assertiveAnnounceTimer);
    assertiveAnnounceTimer = null;
  }
}

function ensureWindowFocusTracking(): void {
  if (focusTrackingBound || typeof window === 'undefined' || typeof document === 'undefined') return;
  focusTrackingBound = true;
  windowFocused = document.hasFocus();

  window.addEventListener('blur', () => {
    windowFocused = false;
    clearQueuedAnnouncements();
  });

  window.addEventListener('focus', () => {
    windowFocused = true;
  });

  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      clearQueuedAnnouncements();
    }
  });
}

export function isWindowActive(): boolean {
  if (typeof document === 'undefined') return false;
  ensureWindowFocusTracking();
  return windowFocused && !document.hidden && document.hasFocus();
}

export function announcePolite(message: string) {
  if (!isWindowActive()) return;
  if (typeof window === 'undefined') {
    const politeAnnouncer = document.getElementById('a11y-announcer') as HTMLDivElement | null;
    if (politeAnnouncer) politeAnnouncer.textContent = message;
    return;
  }
  if (politeAnnounceTimer !== null) {
    window.clearTimeout(politeAnnounceTimer);
  }
  politeAnnounceTimer = window.setTimeout(() => {
    politeAnnounceTimer = null;
    if (!isWindowActive()) return;
    const politeAnnouncer = document.getElementById('a11y-announcer') as HTMLDivElement | null;
    if (politeAnnouncer) politeAnnouncer.textContent = message;
  }, 16);
}

export function announceAssertive(message: string) {
  if (!isWindowActive()) return;
  if (typeof window === 'undefined') {
    const assertiveAnnouncer = document.getElementById('a11y-assertive') as HTMLDivElement | null;
    if (assertiveAnnouncer) assertiveAnnouncer.textContent = message;
    return;
  }
  if (assertiveAnnounceTimer !== null) {
    window.clearTimeout(assertiveAnnounceTimer);
  }
  assertiveAnnounceTimer = window.setTimeout(() => {
    assertiveAnnounceTimer = null;
    if (!isWindowActive()) return;
    const assertiveAnnouncer = document.getElementById('a11y-assertive') as HTMLDivElement | null;
    if (assertiveAnnouncer) assertiveAnnouncer.textContent = message;
  }, 16);
}

export function formatAuthor(displayName: string, handle: string): string {
    const fmt = state.nameDisplayFormat || 'name';
    const cleanHandle = handle ? (handle.startsWith('@') ? handle : `@${handle}`) : '';
    const cleanName = displayName || (handle ? handle : '');

    if (fmt === 'handle') {
        return cleanHandle || cleanName;
    }
    if (fmt === 'nameAndHandle') {
        if (displayName && handle && displayName !== handle) {
            return `${displayName} (${cleanHandle})`;
        }
        return cleanHandle || cleanName;
    }
    // Default: 'name'
    return cleanName;
}

export function getPostAccessibleLabel(article: HTMLElement): string {
    const text = article.dataset.text || "";
    const authorName = article.dataset.authorName || article.dataset.author || "";
    const authorHandle = article.dataset.authorHandle || "";
    const botSuffix = article.dataset.authorIsBot === 'true' ? ` [${i18n.t('sec2.botBadgeAria')}]` : "";
    const opProgressSuffix = article.dataset.opThreadProgress ? ` (${article.dataset.opThreadProgress})` : "";
    const author = `${formatAuthor(authorName, authorHandle)}${botSuffix}${opProgressSuffix}`;
    const createdAt = article.dataset.createdAt || "";
    const dateFormatted = createdAt ? formatPostDate(createdAt) : "";

    let replyContext = "";
    if (!article.dataset.notifReason && article.dataset.replyTo && !article.dataset.replyTo.startsWith('did:')) {
        const replyToHandle = article.dataset.replyTo;
        const replyToName = article.dataset.replyToName || "";
        const formattedReplyTo = formatAuthor(replyToName, replyToHandle);

        const rootAuthorHandle = article.dataset.rootAuthor || "";
        const rootAuthorName = article.dataset.rootAuthorName || "";
        const formattedRoot = rootAuthorHandle ? formatAuthor(rootAuthorName, rootAuthorHandle) : "";

        if (rootAuthorHandle && !rootAuthorHandle.startsWith('did:') && rootAuthorHandle !== replyToHandle) {
            replyContext = i18n.t('a11y.replyToMultiple', { replyTo: formattedReplyTo, rootAuthor: formattedRoot }) + ": ";
        } else {
            replyContext = i18n.t('a11y.replyTo', { replyTo: formattedReplyTo }) + ": ";
        }
    }
    let repostText = "";
    if (article.dataset.repostedBy) {
        repostText = i18n.t('a11y.repostedBy', { author: article.dataset.repostedBy }) + ": ";
    }
    let quoteText = "";
    if (article.dataset.quoteAuthorHandle || article.dataset.quoteText || article.dataset.quoteImageAlts || article.dataset.quoteHasImage === 'true' || article.dataset.quoteVideoAlt !== undefined || article.dataset.quoteExternalTitle || article.dataset.quoteExternalUrl) {
        const qAuthorDisplay = formatAuthor(article.dataset.quoteAuthorName || "", article.dataset.quoteAuthorHandle || "");
        const qAuthor = qAuthorDisplay ? `${qAuthorDisplay}: ` : "";
        let qBody = article.dataset.quoteText ? article.dataset.quoteText : "";
        let qMedia = "";
        if (article.dataset.quoteImageAlts) {
            qMedia += ` [${i18n.t('a11y.images')}: ${article.dataset.quoteImageAlts}]`;
        } else if (article.dataset.quoteHasImage === 'true') {
            qMedia += ` [${i18n.t('a11y.images')}: ${i18n.t('post.noImageDescription')}]`;
        }
        if (article.dataset.quoteVideoAlt !== undefined) {
            const isGif = article.dataset.quoteVideoIsGif === 'true';
            const mediaType = isGif ? 'GIF' : i18n.t('a11y.video');
            const desc = article.dataset.quoteVideoAlt ? i18n.t('a11y.desc', { alt: article.dataset.quoteVideoAlt }) : i18n.t('a11y.noAltDesc');
            qMedia += ` [${mediaType}: ${desc}]`;
        }
        if (article.dataset.quoteExternalTitle) {
            qMedia += ` [${i18n.t('a11y.link')}: ${article.dataset.quoteExternalTitle}${article.dataset.quoteExternalDesc ? ` - ${article.dataset.quoteExternalDesc}` : ""}]`;
        } else if (article.dataset.quoteExternalUrl) {
            qMedia += ` [${i18n.t('a11y.link')}: ${article.dataset.quoteExternalUrl}]`;
        }
        if (!qBody && !qMedia) {
            qBody = i18n.t('post.contentUnavailableFallback');
        }
        quoteText = ` ` + i18n.t('a11y.quoting', { text: `${qAuthor}${qBody}${qMedia}` });
    }
    let altsText = "";
    if (article.dataset.alts) {
        altsText += ` [${i18n.t('a11y.images')}: ${article.dataset.alts}]`;
    } else if (article.dataset.hasImage === 'true') {
        altsText += ` [${i18n.t('a11y.images')}]`;
    }
    if (article.dataset.hasMainVideo === 'true') {
        const isGif = article.dataset.videoIsGif === 'true';
        const mediaType = isGif ? 'GIF' : i18n.t('a11y.video');
        const desc = article.dataset.videoAlt ? i18n.t('a11y.desc', { alt: article.dataset.videoAlt }) : i18n.t('a11y.noAltDesc');
        altsText += ` [${mediaType}: ${desc}]`;
    }
    let metricsText = "";
    if (article.dataset.metrics) {
        metricsText = ` : ${article.dataset.metrics}`;
    }
    let linkText = "";
    if (article.dataset.externalUrl) {
        const title = article.dataset.externalTitle || "";
        const desc = article.dataset.externalDescription || "";
        if (title || desc) {
            linkText = ` Thumbnail: ${title}${desc ? ` - ${desc}` : ""}`;
        } else {
            linkText = ` URL: ${article.dataset.externalUrl}`;
        }
    } else if (article.dataset.text) {
        const urlMatch = article.dataset.text.match(/(https?:\/\/[^\s]+)/);
        if (urlMatch && !article.dataset.text.endsWith(urlMatch[0])) {
            linkText = ` ` + i18n.t('a11y.linkUrl', { url: urlMatch[0] });
        }
    }
    const editedSuffix = article.dataset.editedAt ? `, ${i18n.t('editPost.editedBadge')}` : "";
    let prefix = `${author}${dateFormatted ? `, ${dateFormatted}` : ""}${editedSuffix}: `;
    if (article.dataset.notifReason) {
        prefix = `${author}${dateFormatted ? `, ${dateFormatted}` : ""}${editedSuffix}: `;
    }
    if (article.dataset.mutedWord && article.dataset.mutedShown !== "true") {
        return `${repostText}${replyContext}${prefix}${i18n.t('post.mutedWarning', { word: article.dataset.mutedWord })}`;
    }
    return `${repostText}${replyContext}${prefix}${text}${linkText}${altsText}${quoteText}${metricsText}`;
}

export function announcePost(article: HTMLElement) {
    if (article.dataset.uri) {
       announcePolite(getPostAccessibleLabel(article));
    }
}
