import './style.css';
import { DOM } from './config/dom';
import { setupAuth, initApp } from './controllers/auth';
import { setupShortcuts } from './controllers/shortcuts';
import { setupSearch } from './controllers/search';
import { setupSettings, loadLocalSettings } from './controllers/settings';
import { setupCompose, openComposeModal } from './controllers/compose';
import { setupEditPost } from './controllers/edit_post';
import { setupProfile } from './controllers/profile';
import { switchTab } from './controllers/tabs';
import { setupLinkDelegation } from './controllers/link_router';
import { i18n } from './utils/i18n';

async function bootstrapApp() {
    await i18n.init();
    i18n.translateDOM();

    Object.keys(DOM.tabs).forEach(tabId => {
        const tabEl = DOM.tabs[tabId as keyof typeof DOM.tabs];
        if (tabEl) {
            tabEl.addEventListener('click', () => switchTab(tabId as keyof typeof DOM.tabs));
        }
    });

    const helpTab = document.getElementById('tab-help');
    if (helpTab) {
        helpTab.addEventListener('click', () => {
            const modal = document.getElementById('help-modal') as HTMLDialogElement;
            if (modal && !modal.open) {
                modal.showModal();
                const closeBtn = document.getElementById('btn-close-help') as HTMLElement | null;
                requestAnimationFrame(() => {
                    if (closeBtn && document.activeElement !== closeBtn) {
                        closeBtn.focus();
                    }
                });
            }
        });
    }

    const newPostBtn = document.getElementById('btn-new-post-visual');
    if (newPostBtn) {
        newPostBtn.addEventListener('click', () => {
            openComposeModal('post');
        });
    }

    setupAuth();
    setupShortcuts();
    setupSearch();
    setupSettings();
    setupCompose();
    setupEditPost();
    setupProfile();
    setupLinkDelegation();

    loadLocalSettings();
    await initApp();
}

void bootstrapApp();
