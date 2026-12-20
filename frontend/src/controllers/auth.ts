import { state } from '../config/state';
import { DOM } from '../config/dom';
import { announcePolite, announceAssertive, isWindowActive } from '../utils/a11y';
import { switchTab } from './tabs';
import { loadTimeline } from './timeline';
import { loadNotifications } from './notifications';
import { loadChat, openChatConvo } from './chat';
import { checkAppUpdates } from './updater';
import { hydrateStartupPreferences } from './settings';
import { i18n } from '../utils/i18n';
import { promptDialog } from '../utils/dialog';

/**
 * Resolves the signed-in account's canonical identity.
 *
 * The login form accepts an email or an unnormalised handle, so what the user
 * typed is not a reliable identifier. Ownership checks (delete, pin) compare
 * against the DID recorded here.
 */
export async function captureIdentity(): Promise<void> {
    try {
        const profile = await window.go.services.SocialService.GetProfile(state.loggedInHandle);
        if (profile?.did) state.loggedInDid = profile.did;
        state.loggedInCreatedAt = profile?.createdAt || "";
        state.loggedInTrustedVerifier = Boolean(profile?.trustedVerifier);
        if (profile?.handle) {
            state.loggedInHandle = profile.handle;
            state.currentHandle = profile.handle;
            localStorage.setItem('lastHandle', profile.handle);
        }
    } catch {
        // Not fatal: ownership checks fall back to comparing handles.
    }
}

export function setupAuth() {
    const enterAuthenticatedApp = async (handle: string): Promise<void> => {
        state.loggedInHandle = handle;
        state.currentHandle = handle;
        localStorage.setItem('lastHandle', handle);
        DOM.loginSection.classList.add('hidden');
        DOM.appSections.classList.remove('hidden');
        DOM.mainNav.classList.remove('hidden');
        const newPostBtn = document.getElementById('btn-new-post-visual');
        if (newPostBtn) newPostBtn.classList.remove('hidden');
        state.isAppReady = true;
        await Promise.allSettled([
            captureIdentity(),
            hydrateStartupPreferences(),
            window.go.services.FeedService.GetSavedFeeds().then(feeds => {
                state.savedFeeds = feeds || [];
            }),
        ]);
        switchTab('timeline');
    };

    window.runtime.EventsOn('oauth_auth_url', (authUrl: unknown) => {
        if (typeof authUrl === 'string' && authUrl) {
            announcePolite(i18n.t('v24.oauthOpenedUrl', { url: authUrl }));
        }
    });

    const oauthBtn = document.getElementById('btn-login-oauth');
    if (oauthBtn) {
        oauthBtn.addEventListener('click', async () => {
            const idInput = document.getElementById('identifier') as HTMLInputElement | null;
            const rememberInput = document.getElementById('remember-me') as HTMLInputElement | null;
            const errDiv = document.getElementById('login-error');
            if (errDiv) errDiv.classList.add('hidden');

            const identifier = idInput?.value?.trim() || 'https://bsky.social';
            announcePolite(i18n.t('v24.oauthStarting'));
            try {
                const handle = await window.go.services.AuthService.LoginWithOAuth(identifier, Boolean(rememberInput?.checked));
                announceAssertive(i18n.t('v24.oauthSuccess', { handle }));
                await enterAuthenticatedApp(handle);
            } catch (err: unknown) {
                const msg = i18n.t('v24.oauthError', { err: String(err) });
                announceAssertive(msg);
                if (errDiv) {
                    errDiv.textContent = msg;
                    errDiv.classList.remove('hidden');
                }
            }
        });
    }

    const createAccountBtn = document.getElementById('btn-create-account');
    if (createAccountBtn) {
        createAccountBtn.addEventListener('click', async () => {
            const pdsHost = await promptDialog(i18n.t('v24.createAccountPdsPrompt'), 'https://bsky.social', i18n.t('v24.createAccountBtn'));
            if (!pdsHost || !pdsHost.trim()) return;

            let inviteRequired = false;
            let defaultDomain = '.bsky.social';
            try {
                const desc = await window.go.services.AuthService.DescribeServer(pdsHost.trim());
                const domains = desc?.availableUserDomains || [];
                if (domains.length > 0) defaultDomain = domains[0];
                inviteRequired = Boolean(desc?.inviteCodeRequired);
                const inviteNote = inviteRequired ? i18n.t('v24.createAccountInviteNote') : '';
                announcePolite(i18n.t('v24.createAccountServerInfo', {
                    domains: domains.join(', ') || defaultDomain,
                    inviteNote,
                }));
            } catch (descErr: unknown) {
                announceAssertive(i18n.t('v24.createAccountError', { err: String(descErr) }));
                return;
            }

            const handle = await promptDialog(i18n.t('v24.createAccountHandlePrompt'), `usuario${defaultDomain}`, i18n.t('v24.createAccountBtn'));
            if (!handle || !handle.trim()) return;

            try {
                const avail = await window.go.services.AuthService.CheckHandleAvailability(pdsHost.trim(), handle.trim());
                if (avail && !avail.available) {
                    announceAssertive(i18n.t('v24.createAccountHandleTaken', {
                        suggestions: (avail.suggestions || []).join(', ') || '-',
                    }));
                    return;
                }
                announcePolite(i18n.t('v24.createAccountHandleAvailable', { handle: handle.trim() }));
            } catch {
                // Continue even if a custom PDS does not implement the temp availability endpoint.
            }

            const email = await promptDialog(i18n.t('v24.createAccountEmailPrompt'), '', i18n.t('v24.createAccountBtn'));
            if (!email || !email.trim()) return;
            const password = await promptDialog(i18n.t('v24.createAccountPasswordPrompt'), '', i18n.t('v24.createAccountBtn'));
            if (!password) return;

            let inviteCode = '';
            if (inviteRequired) {
                inviteCode = (await promptDialog(i18n.t('v24.createAccountInvitePrompt'), '', i18n.t('v24.createAccountBtn'))) || '';
            }
            const rememberInput = document.getElementById('remember-me') as HTMLInputElement | null;
            try {
                const createdHandle = await window.go.services.AuthService.CreateAccount({
                    pdsHost: pdsHost.trim(),
                    handle: handle.trim(),
                    email: email.trim(),
                    password,
                    inviteCode: inviteCode.trim() || undefined,
                    remember: Boolean(rememberInput?.checked),
                });
                announceAssertive(i18n.t('v24.createAccountSuccess', { handle: createdHandle }));
                await enterAuthenticatedApp(createdHandle);
            } catch (err: unknown) {
                const msg = i18n.t('v24.createAccountError', { err: String(err) });
                announceAssertive(msg);
                const errDiv = document.getElementById('login-error');
                if (errDiv) {
                    errDiv.textContent = msg;
                    errDiv.classList.remove('hidden');
                }
            }
        });
    }

    const forgotBtn = document.getElementById('btn-forgot-password');
    if (forgotBtn) {
        forgotBtn.addEventListener('click', async () => {
            const idInput = document.getElementById('identifier') as HTMLInputElement | null;
            const defaultEmail = idInput?.value?.includes('@') ? idInput.value : '';
            const email = await promptDialog(i18n.t('extended.resetEmailPrompt'), defaultEmail, i18n.t('extended.forgotPasswordBtn'));
            if (!email || !email.trim()) return;
            try {
                await window.go.services.AuthService.RequestPasswordReset(email.trim());
                announceAssertive(i18n.t('extended.resetEmailSent'));
                const token = await promptDialog(i18n.t('extended.resetTokenPrompt'), '', i18n.t('extended.forgotPasswordBtn'));
                if (!token || !token.trim()) return;
                const newPw = await promptDialog(i18n.t('extended.resetNewPasswordPrompt'), '', i18n.t('extended.forgotPasswordBtn'));
                if (!newPw) return;
                await window.go.services.AuthService.ResetPassword(token.trim(), newPw);
                announceAssertive(i18n.t('extended.resetSuccess'));
            } catch (err: unknown) {
                announceAssertive(i18n.t('extended.resetError', { msg: String(err) }));
            }
        });
    }

    if (DOM.loginForm) {
        DOM.loginForm.addEventListener('submit', async (e) => {
            e.preventDefault();
            const idInput = document.getElementById('identifier') as HTMLInputElement;
            const pwInput = document.getElementById('appPassword') as HTMLInputElement;
            const rememberInput = document.getElementById('remember-me') as HTMLInputElement;
            announcePolite(i18n.t('auth.loggingIn'));
            try {
                const errDiv = document.getElementById('login-error');
                if (errDiv) errDiv.classList.add('hidden');
                
                try {
                    await window.go.services.AuthService.LoginWithFactor(idInput.value, pwInput.value, '', rememberInput.checked);
                } catch (firstErr: unknown) {
                    const errText = String(firstErr);
                    if (errText.includes('AuthFactorTokenRequired')) {
                        const factorToken = await promptDialog(
                            i18n.t('extended.twoFactorPrompt'),
                            '',
                            i18n.t('extended.twoFactorTitle')
                        );
                        if (!factorToken || !factorToken.trim()) {
                            throw firstErr;
                        }
                        await window.go.services.AuthService.LoginWithFactor(idInput.value, pwInput.value, factorToken.trim(), rememberInput.checked);
                    } else {
                        throw firstErr;
                    }
                }
                state.loggedInHandle = idInput.value;
                state.currentHandle = state.loggedInHandle;
                localStorage.setItem('lastHandle', state.loggedInHandle);
                announceAssertive(i18n.t('auth.loginSuccess'));
                DOM.loginSection.classList.add('hidden');
                DOM.appSections.classList.remove('hidden');
                DOM.mainNav.classList.remove('hidden');
                const newPostBtn = document.getElementById('btn-new-post-visual');
                if (newPostBtn) newPostBtn.classList.remove('hidden');
                state.isAppReady = true;
                await Promise.allSettled([
                    captureIdentity(),
                    hydrateStartupPreferences(),
                    window.go.services.FeedService.GetSavedFeeds().then(feeds => {
                        state.savedFeeds = feeds || [];
                    }),
                ]);
                switchTab('timeline');
            } catch (err: unknown) { 
                const msg = i18n.t('auth.loginError', { err: String(err) });
                announceAssertive(msg); 
                const errDiv = document.getElementById('login-error');
                if (errDiv) {
                    errDiv.textContent = msg;
                    errDiv.classList.remove('hidden');
                }
            }
        });
    }

    let pendingNotifsSync = false;
    let pendingChatSync = false;
    let focusSyncTimer: number | null = null;

    window.runtime.EventsOn("new_timeline_posts", () => {
        if (state.currentTab !== 'timeline' || !isWindowActive()) {
            state.tabStates['timeline'].loaded = false;
        }
    });

    window.runtime.EventsOn("new_notifications", () => {
        if (!isWindowActive()) {
            state.tabStates['notifications'].loaded = false;
            pendingNotifsSync = true;
            return;
        }
        if (state.currentTab === 'notifications') {
            if (window.scrollY < 100) {
                void updateNotifications();
            }
        } else {
            state.tabStates['notifications'].loaded = false;
            announcePolite(i18n.t('auth.newNotifications'));
        }
    });

    window.runtime.EventsOn("new_chat_messages", () => {
        if (!isWindowActive()) {
            state.tabStates['chat'].loaded = false;
            pendingChatSync = true;
            return;
        }
        if (state.currentTab === 'chat') {
            void updateChat();
        } else {
            state.tabStates['chat'].loaded = false;
            announcePolite(i18n.t('auth.newChatMessages'));
        }
    });

    window.addEventListener('focus', () => {
        if (!pendingNotifsSync && !pendingChatSync) return;
        if (focusSyncTimer !== null) {
            clearTimeout(focusSyncTimer);
        }
        focusSyncTimer = window.setTimeout(() => {
            focusSyncTimer = null;
            if (!isWindowActive() || !state.isAppReady) return;
            const hasOpenDialog = Boolean(document.querySelector('dialog[open]'));
            if (pendingNotifsSync) {
                pendingNotifsSync = false;
                if (state.currentTab === 'notifications' && window.scrollY < 100 && !hasOpenDialog) {
                    void updateNotifications();
                } else {
                    announcePolite(i18n.t('auth.newNotifications'));
                }
            }
            if (pendingChatSync) {
                pendingChatSync = false;
                if (state.currentTab === 'chat' && !hasOpenDialog) {
                    void updateChat();
                } else {
                    announcePolite(i18n.t('auth.newChatMessages'));
                }
            }
        }, 300);
    });
}

export async function updateTimeline() {
    // loadTimeline does its own fetching and now leaves the feed untouched when
    // that fails, so probing here only cost a second full page every refresh.
    try {
        await loadTimeline(false);
    } catch(err) { console.error(err); }
}

export async function updateNotifications() {
    // Same as updateTimeline: loadNotifications fetches for itself and keeps
    // the list intact on failure, so the probe request was pure duplication.
    try {
        await loadNotifications(false, true);
    } catch(err) { console.error(err); }
}

export async function updateChat() {
    try {
        if (state.currentTab === 'chat') {
            if (!state.activeConvoId) {
                loadChat(false);
            } else {
                const msgsContainer = document.getElementById('chat-messages') as HTMLDivElement;
                if (msgsContainer) {
                    const res = await window.go.services.ChatService.GetMessages(state.activeConvoId, "");
                    if (res && res.messages && res.messages.length > 0 && res.messages.length !== state.currentPosts.length) {
                        window.go.services.ChatService.UpdateReadStatus(state.activeConvoId, res.messages[0].id).catch((e: unknown) => console.error(e));
                        openChatConvo(state.activeConvoId, "", true);
                    }
                }
            }
        } else {
            state.tabStates['chat'].loaded = false;
        }
    } catch(err) { console.error(err); }
}

export async function initApp() {
    const lastHandle = localStorage.getItem('lastHandle');
    if (lastHandle) {
        const idInput = document.getElementById('identifier') as HTMLInputElement;
        if (idInput) idInput.value = lastHandle;
        if (isWindowActive()) {
            idInput?.focus();
        }
    }
    try {
        const handle = await window.go.services.AuthService.RestoreSession();
        if (handle) {
            state.loggedInHandle = handle;
            state.currentHandle = state.loggedInHandle;
            announceAssertive(i18n.t('auth.sessionRestored'));
            DOM.loginSection.classList.add('hidden');
            DOM.appSections.classList.remove('hidden');
            DOM.mainNav.classList.remove('hidden');
            const newPostBtn = document.getElementById('btn-new-post-visual');
            if (newPostBtn) newPostBtn.classList.remove('hidden');
            state.isAppReady = true;
            await Promise.allSettled([
                captureIdentity(),
                hydrateStartupPreferences(),
                window.go.services.FeedService.GetSavedFeeds().then(feeds => {
                    state.savedFeeds = feeds || [];
                }),
            ]);
            switchTab('timeline');
        } else {
            announcePolite(i18n.t('auth.readyToLogin'));
        }
    } catch (err) {
        announcePolite(i18n.t('auth.readyToLogin'));
    }
    checkAppUpdates();
}
