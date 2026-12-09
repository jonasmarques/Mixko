import { esc } from './helpers';
import { i18n } from './i18n';

export function confirmDialog(message: string, title?: string): Promise<boolean> {
  return new Promise((resolve) => {
    const dialogTitle = title || i18n.t('dialog.confirmTitle');
    const dialog = document.createElement('dialog');
    dialog.className = 'custom-dialog modal-content';
    dialog.setAttribute('role', 'alertdialog');
    dialog.setAttribute('aria-modal', 'true');
    dialog.setAttribute('aria-labelledby', 'dialog-title');
    dialog.setAttribute('aria-describedby', 'dialog-desc');
    dialog.style.padding = '20px';
    dialog.style.borderRadius = '8px';
    dialog.style.border = '1px solid var(--border-color, #444)';
    dialog.style.background = 'var(--bg-color, #1e1e2e)';
    dialog.style.color = 'var(--text-color, #fff)';
    dialog.style.maxWidth = '400px';
    dialog.style.width = '90%';

    dialog.innerHTML = `
      <h3 id="dialog-title" style="margin-top:0;">${esc(dialogTitle)}</h3>
      <p id="dialog-desc" style="margin-bottom:20px;">${esc(message)}</p>
      <div style="display:flex; justify-content:flex-end; gap:10px;">
        <button id="dialog-cancel" type="button" style="padding:6px 14px;">${i18n.t('dialog.cancel')}</button>
        <button id="dialog-confirm" autofocus type="button" style="padding:6px 14px; background-color:#d32f2f; color:#fff; border:none; border-radius:4px;">${i18n.t('dialog.confirm')}</button>
      </div>
    `;

    document.body.appendChild(dialog);

    const cleanup = (result: boolean) => {
      dialog.close();
      dialog.remove();
      resolve(result);
    };

    const confirmBtn = dialog.querySelector('#dialog-confirm') as HTMLButtonElement;
    const cancelBtn = dialog.querySelector('#dialog-cancel') as HTMLButtonElement;

    confirmBtn.onclick = () => cleanup(true);
    cancelBtn.onclick = () => cleanup(false);

    dialog.onkeydown = (e) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        cleanup(false);
      }
    };

    dialog.showModal();
    requestAnimationFrame(() => {
      if (confirmBtn && document.activeElement !== confirmBtn) {
        confirmBtn.focus();
      }
    });
  });
}

export function promptDialog(message: string, defaultValue: string = '', title?: string): Promise<string | null> {
  return new Promise((resolve) => {
    const dialogTitle = title || i18n.t('dialog.inputTitle');
    const dialog = document.createElement('dialog');
    dialog.className = 'custom-dialog modal-content';
    dialog.setAttribute('role', 'dialog');
    dialog.setAttribute('aria-modal', 'true');
    dialog.setAttribute('aria-labelledby', 'dialog-title');
    dialog.setAttribute('aria-describedby', 'dialog-desc-sr');
    dialog.style.padding = '20px';
    dialog.style.borderRadius = '8px';
    dialog.style.border = '1px solid var(--border-color, #444)';
    dialog.style.background = 'var(--bg-color, #1e1e2e)';
    dialog.style.color = 'var(--text-color, #fff)';
    dialog.style.maxWidth = '400px';
    dialog.style.width = '90%';

    dialog.innerHTML = `
      <h3 id="dialog-title" style="margin-top:0;">${esc(dialogTitle)}</h3>
      <span id="dialog-desc-sr" class="sr-only"></span>
      <label for="dialog-input" style="display:block; margin-bottom:8px;">${esc(message)}</label>
      <input id="dialog-input" autofocus type="text" value="${esc(defaultValue)}" style="width:100%; padding:8px; margin-bottom:20px; box-sizing:border-box; background:#121212; color:#fff; border:1px solid #555; border-radius:4px;" />
      <div style="display:flex; justify-content:flex-end; gap:10px;">
        <button id="dialog-cancel" type="button" style="padding:6px 14px;">${i18n.t('dialog.cancel')}</button>
        <button id="dialog-submit" type="button" style="padding:6px 14px; background-color:#1976d2; color:#fff; border:none; border-radius:4px;">${i18n.t('dialog.ok')}</button>
      </div>
    `;

    document.body.appendChild(dialog);

    const input = dialog.querySelector('#dialog-input') as HTMLInputElement;
    const submitBtn = dialog.querySelector('#dialog-submit') as HTMLButtonElement;
    const cancelBtn = dialog.querySelector('#dialog-cancel') as HTMLButtonElement;

    const cleanup = (result: string | null) => {
      dialog.close();
      dialog.remove();
      resolve(result);
    };

    submitBtn.onclick = () => cleanup(input.value);
    cancelBtn.onclick = () => cleanup(null);

    input.onkeydown = (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        cleanup(input.value);
      }
    };

    dialog.onkeydown = (e) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        cleanup(null);
      }
    };

    dialog.showModal();
    requestAnimationFrame(() => {
      if (input && document.activeElement !== input) {
        input.focus();
      }
      input?.select();
    });
  });
}

export async function promptReportDetails(title?: string): Promise<{ reasonType: string; reason: string } | null> {
  const categoryChoice = await promptDialog(
    i18n.t('extended.reportCategoryPrompt'),
    '1',
    title || i18n.t('extended.reportCategoryTitle')
  );
  if (categoryChoice === null) return null;

  const choiceMap: Record<string, string> = {
    '1': 'com.atproto.moderation.defs#reasonSpam',
    '2': 'com.atproto.moderation.defs#reasonViolation',
    '3': 'com.atproto.moderation.defs#reasonMisleading',
    '4': 'com.atproto.moderation.defs#reasonSexual',
    '5': 'com.atproto.moderation.defs#reasonRude',
    '6': 'com.atproto.moderation.defs#reasonOther',
  };
  const reasonType = choiceMap[categoryChoice.trim()] || 'com.atproto.moderation.defs#reasonOther';
  const reason = await promptDialog(
    i18n.t('extended.reportReasonPrompt'),
    '',
    title || i18n.t('extended.reportCategoryTitle')
  );
  if (reason === null) return null;
  return { reasonType, reason: reason.trim() };
}

