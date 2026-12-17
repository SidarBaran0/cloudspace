// Sharing receipts stay in memory and are cleared with the login session.
export function createSharingUI({ request, getSession, isDemo }) {
  const $ = (id) => document.getElementById(id);
  const dialog = $('share-dialog');
  const receipts = new Map();
  let selected = null, revision = 0, pending = false;
  const errors = {
    400: 'Check the username or recipient ID. You cannot share a file with yourself.',
    403: 'Only the file owner can manage sharing.',
    404: 'The file or registered recipient was not found, or you no longer own this file.',
  };
  function status(text, error = false) {
    $('share-status').textContent = text;
    $('share-status').className = error ? 'share-error' : '';
    $('share-status').hidden = !text;
  }
  function setBusy(value) {
    pending = value;
    $('submit-share').disabled = value;
    $('submit-revoke').disabled = value;
    for (const button of $('share-receipts').querySelectorAll('button')) button.disabled = value;
  }
  function renderReceipts() {
    $('share-receipts').replaceChildren();
    for (const receipt of receipts.get(String(selected.id))?.values() || []) {
      const row = document.createElement('li');
      const label = document.createElement('span');
      label.textContent = `${receipt.username} · User ID ${receipt.id}`;
      const button = document.createElement('button');
      button.type = 'button'; button.className = 'secondary';
      button.textContent = 'Revoke';
      button.setAttribute('aria-label', `Revoke access for ${receipt.username}`);
      button.disabled = pending;
      button.onclick = () => revoke(receipt.id);
      row.append(label, button); $('share-receipts').append(row);
    }
    if (!$('share-receipts').children.length) {
      const row = document.createElement('li');
      row.textContent = 'No recipients recorded in this session.';
      $('share-receipts').append(row);
    }
  }
  function open(file) {
    selected = file; revision++;
    $('share-filename').textContent = file.filename;
    $('share-form').reset(); $('revoke-form').reset();
    status(''); setBusy(false); renderReceipts();
    $('share-dialog').querySelector('details').open = false;
    dialog.showModal(); $('share-username').focus();
  }
  function close() { revision++; selected = null; dialog.close(); }
  $('close-sharing').onclick = close;
  dialog.addEventListener('cancel', (event) => { event.preventDefault(); close(); });

  $('share-form').onsubmit = async (event) => {
    event.preventDefault();
    if (pending || !selected || isDemo()) return;
    const recipient = $('share-username').value.trim();
    if (!recipient) { status('Enter a registered username.', true); return; }
    const session = getSession(), operation = revision, file = selected;
    setBusy(true); status('Sharing file…');
    try {
      const response = await request(`/files/${encodeURIComponent(file.id)}/shares`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: recipient }),
      }, errors);
      const share = await response.json();
      if (session !== getSession()) return;
      if (String(share.file_id) !== String(file.id) || !Number.isSafeInteger(share.shared_with_user_id) || share.shared_with_user_id <= 0) {
        throw new Error('Sharing may have succeeded, but the confirmation was incomplete. Check with the file owner before trying again.');
      }
      const key = String(file.id);
      if (!receipts.has(key)) receipts.set(key, new Map());
      receipts.get(key).set(share.shared_with_user_id, { id: share.shared_with_user_id, username: recipient });
      if (operation !== revision) return;
      renderReceipts(); $('share-form').reset();
      status(`Shared with ${recipient}. Recipient user ID: ${share.shared_with_user_id}. Keep this ID to revoke access in a later session.`);
    } catch (error) {
      if (session === getSession() && operation === revision) status(error.message, true);
    } finally {
      if (session === getSession() && operation === revision) setBusy(false);
    }
  };
  async function revoke(id) {
    if (pending || !selected || isDemo()) return;
    if (!Number.isSafeInteger(id) || id <= 0) { status('Enter a positive recipient user ID.', true); return; }
    const session = getSession(), operation = revision, file = selected;
    setBusy(true); status('Revoking access…');
    try {
      await request(`/files/${encodeURIComponent(file.id)}/shares/${id}`, { method: 'DELETE' }, errors);
      if (session !== getSession()) return;
      receipts.get(String(file.id))?.delete(id);
      if (operation !== revision) return;
      renderReceipts(); $('revoke-form').reset();
      status('Access revoked. Future downloads by this recipient will be denied.');
    } catch (error) {
      if (session === getSession() && operation === revision) status(error.message, true);
    } finally {
      if (session === getSession() && operation === revision) setBusy(false);
    }
  }
  $('revoke-form').onsubmit = (event) => {
    event.preventDefault(); revoke(Number($('revoke-user-id').value));
  };
  return {
    button(file) {
      const button = document.createElement('button');
      button.className = 'share-file'; button.type = 'button';
      button.textContent = 'Share';
      button.setAttribute('aria-label', `Share ${file.filename}`);
      button.disabled = isDemo();
      if (isDemo()) button.title = 'Sign in to share files with registered users.';
      button.onclick = () => open(file);
      return button;
    },
    reset() { close(); receipts.clear(); setBusy(false); status(''); },
  };
}
