import { state } from '../config/state';
import { announceAssertive, announcePolite } from '../utils/a11y';
import { confirmDialog } from '../utils/dialog';
import { formatPostDate } from '../utils/format';
import { countGraphemes, esc, escUrl, linkify } from '../utils/helpers';
import { i18n, translateError } from '../utils/i18n';
import { MentionAutocomplete } from '../components/mention_autocomplete';
import { applyEditedPostToDom } from '../components/post';
import {
    areStringArraysEqual,
    formatTimeRemaining,
    getAccountEditEligibility,
    getEditTimeRemaining,
    isEditUnconfirmed,
    markEditUnconfirmed,
    resolveEditedLangs,
} from '../utils/edit_post_helpers';
import type { EditablePostDTO, PostDTO } from '../types/dto';

interface ActiveEditSession {
    article: HTMLElement;
    editable: EditablePostDTO;
    initialText: string;
    initialLangs: string[];
    initialSelectedLang: string;
    initialAlts: string[];
    initialSelfLabels: string[];
    isSaving: boolean;
    timerId: number | null;
    warnedThirtySeconds: boolean;
    handledTimeUp: boolean;
}

let activeSession: ActiveEditSession | null = null;
let editMentionAutocomplete: MentionAutocomplete | null = null;
let isClosingConfirmed = false;
let isOpeningEdit = false;

function getEditModalElements() {
    return {
        modal: document.getElementById('edit-post-modal') as HTMLDialogElement | null,
        form: document.getElementById('edit-post-form') as HTMLFormElement | null,
        timerEl: document.getElementById('edit-post-timer') as HTMLElement | null,
        expiredBanner: document.getElementById('edit-post-expired-banner') as HTMLElement | null,
        textInput: document.getElementById('edit-post-text') as HTMLTextAreaElement | null,
        charCounter: document.getElementById('edit-post-char-counter') as HTMLElement | null,
        imagesSection: document.getElementById('edit-post-images-section') as HTMLElement | null,
        imagesContainer: document.getElementById('edit-post-images-container') as HTMLElement | null,
        mediaNote: document.getElementById('edit-post-media-note') as HTMLElement | null,
        selfLabelsFieldset: document.getElementById('edit-post-self-labels-fieldset') as HTMLFieldSetElement | null,
        selfLabelsLockedNote: document.getElementById('edit-post-self-labels-locked-note') as HTMLElement | null,
        langSelect: document.getElementById('edit-post-language') as HTMLSelectElement | null,
        btnCancel: document.getElementById('btn-cancel-edit-post') as HTMLButtonElement | null,
        btnSubmit: document.getElementById('btn-submit-edit-post') as HTMLButtonElement | null,
    };
}

function stopEditTimer(): void {
    if (activeSession?.timerId !== null && activeSession?.timerId !== undefined) {
        window.clearInterval(activeSession.timerId);
        activeSession.timerId = null;
    }
}

function getCurrentFormValues() {
    const els = getEditModalElements();
    const text = els.textInput?.value ?? '';
    const langVal = els.langSelect?.value ?? '';
    const altInputs = els.imagesContainer
        ? Array.from(els.imagesContainer.querySelectorAll<HTMLInputElement>('.edit-post-alt-input'))
        : [];
    const alts = altInputs.map(inp => inp.value);
    const addedLabels: string[] = [];
    if (activeSession && els.selfLabelsFieldset && !els.selfLabelsFieldset.classList.contains('hidden')) {
        els.selfLabelsFieldset.querySelectorAll<HTMLInputElement>('.edit-post-self-label:checked').forEach(cb => {
            if (!cb.disabled && !activeSession!.initialSelfLabels.includes(cb.value)) {
                addedLabels.push(cb.value);
            }
        });
    }
    return { text, langVal, alts, addedLabels };
}

function computeEditDirtyState() {
    if (!activeSession) {
        return {
            textChanged: false,
            langsChanged: false,
            altsChanged: false,
            labelsChanged: false,
            isChanged: false,
            nextLangs: [] as string[],
            text: '',
            alts: [] as string[],
            addedLabels: [] as string[],
        };
    }
    const { text, langVal, alts, addedLabels } = getCurrentFormValues();
    const textChanged = text !== activeSession.initialText;
    const nextLangs = resolveEditedLangs(
        activeSession.initialLangs,
        activeSession.initialSelectedLang,
        langVal,
    );
    const langsChanged = !areStringArraysEqual(activeSession.initialLangs, nextLangs);
    const altsChanged = !areStringArraysEqual(activeSession.initialAlts, alts);
    const labelsChanged = addedLabels.length > 0;
    return {
        textChanged,
        langsChanged,
        altsChanged,
        labelsChanged,
        isChanged: textChanged || langsChanged || altsChanged || labelsChanged,
        nextLangs,
        text,
        alts,
        addedLabels,
    };
}

function updateEditCharCounter(text: string): void {
    const { charCounter } = getEditModalElements();
    if (!charCounter) return;
    const remaining = 300 - countGraphemes(text);
    charCounter.textContent = i18n.t('compose.charsRemaining', { count: remaining.toString() });
    if (remaining <= 5) {
        charCounter.style.color = 'var(--danger-text, #d32f2f)';
        charCounter.style.fontWeight = 'bold';
        announceAssertive(i18n.t('compose.warnRemaining', { count: remaining.toString() }));
    } else {
        charCounter.style.color = 'var(--text-muted, #555)';
        charCounter.style.fontWeight = 'normal';
    }
}

function updateEditSaveState(): void {
    const els = getEditModalElements();
    if (!activeSession || !els.btnSubmit) return;
    const dirty = computeEditDirtyState();
    const graphemes = countGraphemes(dirty.text);
    const hasContent = dirty.text.trim().length > 0 || activeSession.editable.hasEmbed;
    const remaining = getEditTimeRemaining(activeSession.editable.indexedAt);
    const canSave =
        dirty.isChanged &&
        hasContent &&
        graphemes <= 300 &&
        remaining > 0 &&
        !activeSession.isSaving;
    els.btnSubmit.disabled = !canSave;
}

function refreshEditTimerDisplay(): void {
    if (!activeSession) return;
    const els = getEditModalElements();
    const remaining = getEditTimeRemaining(activeSession.editable.indexedAt);
    const formatted = formatTimeRemaining(remaining);

    if (els.timerEl) {
        els.timerEl.textContent = i18n.t('editPost.timeRemainingLabel', { time: formatted });
        els.timerEl.classList.toggle('time-running-out', remaining <= 30_000);
    }

    if (remaining > 0 && remaining <= 30_000 && !activeSession.warnedThirtySeconds) {
        activeSession.warnedThirtySeconds = true;
        announcePolite(i18n.t('editPost.thirtySecondsLeft'));
    }

    if (remaining <= 0 && !activeSession.isSaving && !activeSession.handledTimeUp) {
        activeSession.handledTimeUp = true;
        stopEditTimer();
        if (els.expiredBanner) {
            els.expiredBanner.textContent = i18n.t('editPost.windowExpiredModal');
            els.expiredBanner.classList.remove('hidden');
        }
        if (els.btnSubmit) {
            els.btnSubmit.disabled = true;
        }
        removeEditButtonFromUri(activeSession.editable.uri);
        announceAssertive(i18n.t('editPost.windowExpiredModal'));
    }
}

function removeEditButtonFromUri(uri: string): void {
    if (!uri) return;
    document.querySelectorAll<HTMLElement>('article.post-item').forEach(art => {
        if (art.dataset.uri === uri) {
            art.querySelector('.btn-edit-post')?.remove();
        }
    });
}

function forceCloseEditModal(): void {
    const articleToFocus = activeSession?.article ?? null;
    stopEditTimer();
    editMentionAutocomplete?.close();
    activeSession = null;

    const { modal } = getEditModalElements();
    if (modal && modal.open) {
        isClosingConfirmed = true;
        modal.close();
        isClosingConfirmed = false;
    }

    if (articleToFocus && articleToFocus.isConnected) {
        requestAnimationFrame(() => {
            articleToFocus.focus();
        });
    }
}

async function requestCloseEditModal(): Promise<void> {
    if (!activeSession) {
        forceCloseEditModal();
        return;
    }
    if (activeSession.isSaving) {
        return;
    }
    if (editMentionAutocomplete?.isOpen()) {
        editMentionAutocomplete.close();
        return;
    }
    const dirty = computeEditDirtyState();
    const remaining = getEditTimeRemaining(activeSession.editable.indexedAt);
    if (!dirty.isChanged || remaining <= 0) {
        forceCloseEditModal();
        return;
    }
    const confirmed = await confirmDialog(
        i18n.t('editPost.confirmDiscardMessage'),
        i18n.t('editPost.confirmDiscardTitle'),
    );
    if (confirmed) {
        forceCloseEditModal();
    } else {
        getEditModalElements().textInput?.focus();
    }
}

function populateEditModal(article: HTMLElement, editable: EditablePostDTO): void {
    const els = getEditModalElements();
    if (!els.modal || !els.textInput || !els.langSelect || !els.btnSubmit) return;

    stopEditTimer();

    const initialLangs = Array.isArray(editable.langs) ? [...editable.langs] : [];
    const initialSelectedLang = initialLangs[0] || '';
    const images = Array.isArray(editable.images) ? editable.images : [];
    const initialAlts = images.map(img => img.alt || '');
    const initialSelfLabels = Array.isArray(editable.selfLabels) ? [...editable.selfLabels] : [];

    els.langSelect.querySelectorAll('option[data-dynamic-lang="true"]').forEach(opt => opt.remove());
    if (initialSelectedLang && !Array.from(els.langSelect.options).some(opt => opt.value === initialSelectedLang)) {
        const dynOpt = document.createElement('option');
        dynOpt.value = initialSelectedLang;
        dynOpt.textContent = initialSelectedLang;
        dynOpt.dataset.dynamicLang = 'true';
        els.langSelect.appendChild(dynOpt);
    }
    els.langSelect.value = initialSelectedLang;

    els.textInput.value = editable.text || '';
    els.textInput.disabled = false;

    if (els.expiredBanner) {
        els.expiredBanner.textContent = '';
        els.expiredBanner.classList.add('hidden');
    }

    if (els.imagesContainer && els.imagesSection) {
        els.imagesContainer.innerHTML = '';
        if (images.length > 0) {
            els.imagesSection.classList.remove('hidden');
            images.forEach((img, idx) => {
                const row = document.createElement('div');
                row.className = 'edit-post-image-row';

                if (img.thumb) {
                    const thumbEl = document.createElement('img');
                    thumbEl.src = escUrl(img.thumb);
                    thumbEl.alt = img.alt || i18n.t('post.attachedImageAlt');
                    thumbEl.className = 'edit-post-image-thumb';
                    row.appendChild(thumbEl);
                }

                const fieldWrap = document.createElement('div');
                fieldWrap.className = 'edit-post-image-field';

                const inputId = `edit-post-alt-${idx}`;
                const label = document.createElement('label');
                label.htmlFor = inputId;
                label.textContent = i18n.t('editPost.altImgLabel', { index: String(idx + 1) });

                const input = document.createElement('input');
                input.type = 'text';
                input.id = inputId;
                input.className = 'edit-post-alt-input';
                input.value = img.alt || '';
                input.placeholder = i18n.t('editPost.altImgPlaceholder');
                input.addEventListener('input', updateEditSaveState);

                fieldWrap.appendChild(label);
                fieldWrap.appendChild(input);
                row.appendChild(fieldWrap);
                els.imagesContainer!.appendChild(row);
            });
        } else {
            els.imagesSection.classList.add('hidden');
        }
    }

    if (els.mediaNote) {
        if (editable.hasEmbed) {
            els.mediaNote.textContent = i18n.t('editPost.mediaReadOnlyNote');
            els.mediaNote.classList.remove('hidden');
        } else {
            els.mediaNote.textContent = '';
            els.mediaNote.classList.add('hidden');
        }
    }

    if (els.selfLabelsFieldset) {
        if (editable.canAddSelfLabels) {
            els.selfLabelsFieldset.classList.remove('hidden');
            els.selfLabelsFieldset.querySelectorAll<HTMLInputElement>('.edit-post-self-label').forEach(cb => {
                const isLocked = initialSelfLabels.includes(cb.value);
                cb.checked = isLocked;
                cb.disabled = isLocked;
            });
            if (els.selfLabelsLockedNote) {
                if (initialSelfLabels.length > 0) {
                    els.selfLabelsLockedNote.textContent = i18n.t('editPost.selfLabelsLockedNote');
                    els.selfLabelsLockedNote.classList.remove('hidden');
                } else {
                    els.selfLabelsLockedNote.textContent = '';
                    els.selfLabelsLockedNote.classList.add('hidden');
                }
            }
        } else {
            els.selfLabelsFieldset.classList.add('hidden');
            if (els.selfLabelsLockedNote) {
                els.selfLabelsLockedNote.classList.add('hidden');
            }
        }
    }

    els.btnSubmit.textContent = i18n.t('editPost.submitBtn');
    if (els.btnCancel) els.btnCancel.disabled = false;

    activeSession = {
        article,
        editable,
        initialText: editable.text || '',
        initialLangs,
        initialSelectedLang,
        initialAlts,
        initialSelfLabels,
        isSaving: false,
        timerId: null,
        warnedThirtySeconds: false,
        handledTimeUp: false,
    };

    updateEditCharCounter(activeSession.initialText);
    refreshEditTimerDisplay();
    updateEditSaveState();

    activeSession.timerId = window.setInterval(() => {
        refreshEditTimerDisplay();
        updateEditSaveState();
    }, 1000);

    if (!els.modal.open) {
        els.modal.showModal();
    }

    const remainingFormatted = formatTimeRemaining(getEditTimeRemaining(editable.indexedAt));
    announceAssertive(i18n.t('editPost.modalOpened', { time: remainingFormatted }));

    requestAnimationFrame(() => {
        els.textInput?.focus();
        if (els.textInput) {
            const len = els.textInput.value.length;
            els.textInput.setSelectionRange(len, len);
        }
    });
}

export async function tryEditFocusedPost(article: HTMLElement | null): Promise<void> {
    if (isOpeningEdit) return;

    if (!article || !article.dataset.uri) {
        announceAssertive(i18n.t('shortcuts.noPostFocused'));
        return;
    }

    const authorDid = article.dataset.authorDid || '';
    const authorHandle = article.dataset.authorHandle || article.dataset.author || '';
    const isOwner = Boolean(
        (authorDid && state.loggedInDid && authorDid === state.loggedInDid) ||
        (authorHandle && state.loggedInHandle && authorHandle === state.loggedInHandle),
    );
    if (!isOwner) {
        announceAssertive(i18n.t('editPost.onlyEditOwn'));
        return;
    }

    const uri = article.dataset.uri;
    if (article.dataset.editedAt) {
        announceAssertive(i18n.t('editPost.alreadyEdited'));
        return;
    }

    if (isEditUnconfirmed(uri)) {
        announceAssertive(i18n.t('editPost.editPendingConfirmation'));
        return;
    }

    const indexedAt = article.dataset.createdAt || '';
    if (indexedAt && getEditTimeRemaining(indexedAt) <= 0) {
        removeEditButtonFromUri(uri);
        announceAssertive(i18n.t('editPost.windowExpired'));
        return;
    }

    const eligibility = getAccountEditEligibility(state.loggedInCreatedAt || undefined);
    if (!eligibility.eligible) {
        announceAssertive(i18n.t('editPost.accountTooNew', { days: String(eligibility.daysLeft) }));
        return;
    }

    isOpeningEdit = true;
    announcePolite(i18n.t('editPost.loadingPost'));
    try {
        const editable = await window.go.services.PostBuilderService.GetEditablePost(uri);
        if (!editable) {
            announceAssertive(i18n.t('editPost.loadError', { error: '' }));
            return;
        }
        if (editable.editedAt) {
            article.dataset.editedAt = editable.editedAt;
            removeEditButtonFromUri(uri);
            announceAssertive(i18n.t('editPost.alreadyEdited'));
            return;
        }
        if (getEditTimeRemaining(editable.indexedAt) <= 0) {
            removeEditButtonFromUri(uri);
            announceAssertive(i18n.t('editPost.windowExpired'));
            return;
        }
        populateEditModal(article, editable);
    } catch (err: unknown) {
        const raw = err instanceof Error ? err.message : String(err ?? '');
        if (raw.includes('mixko.err.editAlreadyEdited')) {
            removeEditButtonFromUri(uri);
        }
        announceAssertive(i18n.t('editPost.loadError', { error: translateError(err) }));
    } finally {
        isOpeningEdit = false;
    }
}

export async function openEditHistoryModal(uri: string, triggerEl?: HTMLElement | null): Promise<void> {
    const modal = document.getElementById('edit-history-modal') as HTMLDialogElement | null;
    const titleEl = document.getElementById('edit-history-title');
    const container = document.getElementById('edit-history-container');
    const closeBtn = document.getElementById('btn-close-edit-history') as HTMLButtonElement | null;
    if (!modal || !titleEl || !container || !closeBtn) return;

    titleEl.textContent = i18n.t('editPost.historyTitle');
    container.innerHTML = `<p>${esc(i18n.t('modals.loading'))}</p>`;

    closeBtn.onclick = () => modal.close();
    modal.onclose = () => {
        announcePolite(i18n.t('shortcuts.modalClosed'));
        if (triggerEl && triggerEl.isConnected) {
            requestAnimationFrame(() => triggerEl.focus());
        }
    };

    if (!modal.open) {
        modal.showModal();
    }
    announcePolite(i18n.t('editPost.loadingHistory'));

    try {
        const res = await window.go.services.FeedService.GetPostVersions(uri);
        const versions: PostDTO[] = res?.versions || [];
        container.innerHTML = '';

        if (versions.length === 0) {
            container.innerHTML = `<p role="alert">${esc(i18n.t('editPost.historyEmpty'))}</p>`;
            requestAnimationFrame(() => closeBtn.focus());
            return;
        }

        const versionItems: HTMLElement[] = [];
        versions.forEach((version, idx) => {
            const previous = versions[idx + 1];
            const versionLabel =
                idx === versions.length - 1
                    ? i18n.t('editPost.versionOriginal')
                    : idx === 0
                        ? i18n.t('editPost.versionCurrentEdited')
                        : i18n.t('editPost.versionPreviousEdit');

            const timestampRaw = version.editedAt || version.createdAt || '';
            const timestampFormatted = timestampRaw ? formatPostDate(timestampRaw) : '';

            const altEdited = Boolean(
                previous && !areStringArraysEqual(previous.imageAlts || [], version.imageAlts || []),
            );
            const langChanged = Boolean(
                previous && !areStringArraysEqual(previous.langs || [], version.langs || []),
            );

            const badges: string[] = [];
            if (altEdited) badges.push(i18n.t('editPost.badgeAltEdited'));
            if (langChanged) badges.push(i18n.t('editPost.badgeLangChanged'));

            const badgesHtml = badges.length > 0
                ? `<div class="edit-history-badges">${badges.map(b => `<span class="edit-history-badge">${esc(b)}</span>`).join('')}</div>`
                : '';

            const altsHtml = version.imageAlts && version.imageAlts.length > 0
                ? `<div class="post-alts"><small><strong>${esc(i18n.t('post.imagesTitle'))}</strong> ${esc(version.imageAlts.map(a => a && a.trim() ? a : i18n.t('post.noImageDescription')).join(' | '))}</small></div>`
                : '';

            const metricsText = i18n.t('post.metricsReplies', {
                replies: String(version.replyCount || 0),
                reposts: String(version.repostCount || 0),
                likes: String(version.likeCount || 0),
            });

            const item = document.createElement('div');
            item.className = 'edit-history-item';
            item.setAttribute('role', 'listitem');
            item.setAttribute('tabindex', idx === 0 ? '0' : '-1');
            item.innerHTML = `
                <div class="edit-history-item-header">
                    <strong>${esc(versionLabel)}</strong>
                    ${timestampFormatted ? `<small>${esc(timestampFormatted)}</small>` : ''}
                </div>
                <div class="edit-history-item-body">
                    <p>${version.text ? linkify(version.text) : esc(i18n.t('post.attachedMediaFallback'))}</p>
                    ${altsHtml}
                    ${badgesHtml}
                </div>
                <div class="edit-history-item-metrics"><small>${esc(metricsText)}</small></div>
            `;

            const ariaParts = [
                versionLabel,
                timestampFormatted,
                version.text || '',
                badges.join(', '),
                metricsText,
            ].filter(Boolean);
            item.setAttribute('aria-label', ariaParts.join('. '));

            item.addEventListener('keydown', ev => {
                if (ev.key === 'ArrowDown' || ev.key.toLowerCase() === 'j') {
                    ev.preventDefault();
                    ev.stopPropagation();
                    const next = versionItems[idx + 1];
                    if (next) {
                        item.setAttribute('tabindex', '-1');
                        next.setAttribute('tabindex', '0');
                        next.focus();
                    }
                } else if (ev.key === 'ArrowUp' || ev.key.toLowerCase() === 'k') {
                    ev.preventDefault();
                    ev.stopPropagation();
                    const prev = versionItems[idx - 1];
                    if (prev) {
                        item.setAttribute('tabindex', '-1');
                        prev.setAttribute('tabindex', '0');
                        prev.focus();
                    } else {
                        item.setAttribute('tabindex', '-1');
                        closeBtn.focus();
                    }
                }
            });

            container.appendChild(item);
            versionItems.push(item);
        });

        closeBtn.onkeydown = ev => {
            if (ev.key === 'ArrowDown' || ev.key.toLowerCase() === 'j') {
                ev.preventDefault();
                ev.stopPropagation();
                if (versionItems[0]) {
                    versionItems[0].setAttribute('tabindex', '0');
                    versionItems[0].focus();
                }
            } else if (ev.key === 'ArrowUp' || ev.key.toLowerCase() === 'k') {
                ev.preventDefault();
                ev.stopPropagation();
                const last = versionItems[versionItems.length - 1];
                if (last) {
                    last.setAttribute('tabindex', '0');
                    last.focus();
                }
            }
        };

        announceAssertive(i18n.t('editPost.historyLoaded', { count: String(versions.length) }));
        requestAnimationFrame(() => {
            (versionItems[0] || closeBtn).focus();
        });
    } catch (err: unknown) {
        container.innerHTML = `<p role="alert">${esc(i18n.t('editPost.historyError', { error: translateError(err) }))}</p>`;
        announceAssertive(i18n.t('editPost.historyError', { error: translateError(err) }));
        requestAnimationFrame(() => closeBtn.focus());
    }
}

export function setupEditPost(): void {
    const els = getEditModalElements();
    if (!els.modal || !els.form || !els.textInput) return;

    editMentionAutocomplete = new MentionAutocomplete(els.textInput);

    els.textInput.addEventListener('input', () => {
        const val = els.textInput?.value ?? '';
        updateEditCharCounter(val);
        updateEditSaveState();
    });

    els.langSelect?.addEventListener('change', updateEditSaveState);

    els.selfLabelsFieldset?.querySelectorAll<HTMLInputElement>('.edit-post-self-label').forEach(cb => {
        cb.addEventListener('change', updateEditSaveState);
    });

    els.btnCancel?.addEventListener('click', () => {
        void requestCloseEditModal();
    });

    els.modal.addEventListener('cancel', e => {
        e.preventDefault();
        if (!isClosingConfirmed) {
            void requestCloseEditModal();
        }
    });

    els.form.addEventListener('submit', async e => {
        e.preventDefault();
        if (!activeSession || activeSession.isSaving) return;

        const session = activeSession;
        const dirty = computeEditDirtyState();
        const remaining = getEditTimeRemaining(session.editable.indexedAt);
        if (remaining <= 0) {
            refreshEditTimerDisplay();
            return;
        }
        if (!dirty.isChanged) {
            announceAssertive(i18n.t('errors.editNoChanges'));
            return;
        }
        if (dirty.text.trim() === '' && !session.editable.hasEmbed) {
            announceAssertive(i18n.t('errors.editEmptyPost'));
            els.textInput?.focus();
            return;
        }
        const graphemes = countGraphemes(dirty.text);
        if (graphemes > 300) {
            announceAssertive(i18n.t('compose.tooLongPost', { length: String(graphemes) }));
            els.textInput?.focus();
            return;
        }

        session.isSaving = true;
        if (els.btnSubmit) {
            els.btnSubmit.disabled = true;
            els.btnSubmit.textContent = i18n.t('editPost.saving');
        }
        if (els.btnCancel) els.btnCancel.disabled = true;
        announcePolite(i18n.t('editPost.saving'));

        try {
            const result = await window.go.services.PostBuilderService.EditPost({
                uri: session.editable.uri,
                originalCid: session.editable.cid,
                text: dirty.text,
                textChanged: dirty.textChanged,
                langs: dirty.nextLangs,
                imageAlts: dirty.alts,
                addedSelfLabels: dirty.addedLabels,
            });
            applyEditedPostToDom(result);
            forceCloseEditModal();
            announceAssertive(i18n.t('editPost.saveSuccess'));
        } catch (err: unknown) {
            const raw = err instanceof Error ? err.message : String(err ?? '');
            if (raw.includes('mixko.err.editNotConfirmed')) {
                markEditUnconfirmed(session.editable.uri);
                removeEditButtonFromUri(session.editable.uri);
                forceCloseEditModal();
                announceAssertive(translateError(err));
                return;
            }
            session.isSaving = false;
            if (els.btnCancel) els.btnCancel.disabled = false;
            if (els.btnSubmit) {
                els.btnSubmit.textContent = i18n.t('editPost.submitBtn');
            }
            updateEditSaveState();
            announceAssertive(i18n.t('editPost.saveError', { error: translateError(err) }));
        }
    });
}
