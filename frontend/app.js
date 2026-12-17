import { API_BASE_URL, UPLOAD_FIELD } from './config.js';
import { createSharingUI } from './sharing.js';
import keycloak from './keycloak.js';

const $ = (id) => document.getElementById(id);
const apiUrl = (path) => API_BASE_URL.replace(/\/$/, '') + path;
let username = '', demo = false, files = [], busy = false;
let generation = 0, listing = 0;
let collection = 'owned', sharedFiles = [], sharedByMe = [];
const sharing = createSharingUI({ request, getSession: () => generation, isDemo: () => demo });

// Tokens and demo uploads live in memory; refreshing ends the session.
const sample = [
  { id: '1', filename: 'Cloud computing — lecture notes.pdf', size: 2457600, uploaded_at: '2026-10-28T10:30:00Z' },
  { id: '2', filename: 'Project architecture.png', size: 839680, uploaded_at: '2026-10-27T14:00:00Z' },
  { id: '3', filename: 'DAT515 project proposal.pdf', size: 346112, uploaded_at: '2026-10-25T09:00:00Z' },
  { id: '4', filename: 'Research & references.txt', size: 5120, uploaded_at: '2026-10-24T12:00:00Z' },
  { id: '5', filename: 'Assignment resources.zip', size: 7340032, uploaded_at: '2026-10-21T08:00:00Z' },
];

function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.classList.add('icon');
  svg.setAttribute('aria-hidden', 'true');
  const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
  use.setAttribute('href', `#i-${name}`);
  svg.append(use);
  return svg;
}

function resetUploadButton() {
  $('upload-button').replaceChildren(icon('upload'), document.createTextNode(' Upload a file'));
}

function resetDownloadButton(button) {
  button.replaceChildren(icon('download'), document.createTextNode('Download'));
}

function bytes(value) {
  const n = Number(value) || 0;
  if (n < 1024) return `${n} B`;
  if (n < 1048576) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1048576).toFixed(1)} MB`;
}

function message(text, error = false) {
  $('message').textContent = text;
  $('message').className = error ? 'error' : '';
  $('message').hidden = !text;
  if (error) $('message').scrollIntoView({ block: 'nearest' });
}

function view(loggedIn) {
  $('login-view').hidden = loggedIn;
  $('dashboard').hidden = !loggedIn;
  $('logout').hidden = !loggedIn;
  $('link-keycloak-button').hidden = !loggedIn || demo;
  $('demo-banner').hidden = !demo;
  $('avatar').textContent = (username || 'G')[0].toUpperCase();
  $('mode-label').textContent = loggedIn ? username : 'Personal workspace';
  if (!loggedIn) { files = []; sharedFiles = []; sharedByMe = []; collection = 'owned'; render(); }
}

function logout() {
  generation++;
  listing++;
  username = ''; demo = false; files = []; sharedFiles = []; sharedByMe = []; collection = 'owned';
  sharing.reset();
  $('password').value = '';
  $('password').type = 'password';
  $('toggle-password').setAttribute('aria-pressed', 'false');
  $('toggle-password').setAttribute('aria-label', 'Show password');
  $('search').value = '';
  message('');
  view(false);
}

async function request(path, options = {}, errorMessages = {}) {
  const session = generation;
  const headers = new Headers(options.headers);
  let response;
  try {
    response = await fetch(apiUrl(path), {
      ...options,
      headers,
      credentials: 'same-origin',
      redirect: 'error',
      signal: AbortSignal.timeout(100000),
    });
  } catch {
    if (session !== generation) throw new Error('Session changed.');
    throw new Error('Could not reach the API. Check the backend connection and try again.');
  }
  if (session !== generation) throw new Error('Session changed.');
  if (response.status === 401) {
    if (path === '/login') throw new Error('Incorrect username or password. Please try again.');
    if (path === '/session') throw new Error('No active session.');
    logout();
    message('Your session expired. Please sign in again.', true);
    throw new Error('Your session expired. Please sign in again.');
  }
  if (!response.ok) {
    const errors = {
      400: 'The server rejected the request. For uploads, choose a smaller file (the 10 MiB limit includes form data).',
      403: 'You do not have permission to access this file.',
      404: 'This API endpoint or file was not found. Check the configured backend.',
      413: 'The upload is too large. Choose a smaller file; the server limit is 10 MiB including form data.',
      502: 'The backend or its storage could not be reached. Check your port-forward or API address.',
      503: 'Storage is temporarily unavailable. Please try again later.',
    };
    throw new Error(errorMessages[response.status] || errors[response.status] || `The request failed (${response.status}). Please try again.`);
  }
  return response;
}

async function restoreSession() {
  try {
    const response = await request('/session');
    const data = await response.json();

    if (typeof data.username !== 'string' || !data.username.trim()) {
      throw new Error('The API returned an unexpected session response.');
    }

    username = data.username;
    demo = false;
    files = [];
    sharedFiles = [];
    sharedByMe = [];
    collection = 'owned';
    sharing.reset();

    render();
    view(true);
    await load();
    return true;
  } catch (error) {
    if (error.message !== 'No active session.') {
      message(`Could not restore your session: ${error.message}`, true);
    }
    return false;
  }
}

function uploadedDate(value) {
  // PostgreSQL uploaded_at::text uses a space and may end in a short +00 offset.
  const normalized = String(value ?? '').replace(' ', 'T').replace(/([+-]\d{2})$/, '$1:00');
  const date = new Date(normalized);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleDateString('en-GB', {
    day: 'numeric', month: 'short', year: 'numeric',
  });
}

function render() {
  const query = $('search').value.toLowerCase();
  const received = collection === 'shared';
  const outgoing = collection === 'outgoing';
  const currentFiles = received ? sharedFiles : outgoing ? sharedByMe : files;
  const visible = currentFiles.filter((file) => file.filename.toLowerCase().includes(query));
  $('file-list').replaceChildren();
  for (const file of visible) {
    const row = document.createElement('tr');
    const name = document.createElement('td');
    const icon = document.createElement('span');
    const ext = file.filename.split('.').pop().toLowerCase();
    const image = ['png', 'jpg', 'jpeg', 'svg'].includes(ext);
    const archive = ['zip', 'tar', 'gz'].includes(ext);
    icon.className = `file-icon ${ext === 'pdf' ? 'pdf' : image ? 'image' : archive ? 'archive' : ''}`;
    const fileSvg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    fileSvg.classList.add('icon');
    const use = document.createElementNS('http://www.w3.org/2000/svg', 'use');
    use.setAttribute('href', `#i-${image ? 'image' : archive ? 'archive' : 'file'}`);
    fileSvg.append(use);
    icon.append(fileSvg);
    icon.setAttribute('aria-hidden', 'true');
    const text = document.createElement('span');
    text.textContent = file.filename;
    const nameContent = document.createElement('div');
    nameContent.className = 'file-name';
    nameContent.append(icon, text);
    name.append(nameContent);
    text.title = file.filename;
    if (received || outgoing) {
  const person = document.createElement('small');
  person.className = 'file-owner';
  person.textContent = received
    ? `Shared by ${file.owner_username || 'another user'}`
    : `Shared with ${file.shared_with_username || 'another user'}`;
  name.append(person);

    }
    const size = document.createElement('td');
    size.textContent = bytes(file.size);
    const date = document.createElement('td');
    date.textContent = uploadedDate(file.uploaded_at);
    const action = document.createElement('td');
    const button = document.createElement('button');
    button.className = 'download';
    resetDownloadButton(button);
    button.setAttribute('aria-label', `Download ${file.filename}`);
    button.onclick = () => download(file, button);
    action.append(button);
    if (!received && !outgoing) action.append(sharing.button(file));
    row.append(name, size, date, action);
    $('file-list').append(row);
  }
  $('nav-count').textContent = files.length;
  $('owned-tab').setAttribute('aria-pressed', String(!received && !outgoing));
$('shared-tab').setAttribute('aria-pressed', String(received));
$('shared-by-me-tab').setAttribute('aria-pressed', String(outgoing));

$('collection-title').textContent = received
  ? 'Shared with me'
  : outgoing ? 'Shared by me' : 'Your collection';

$('collection-description').textContent = received
  ? 'Files you can download. Ownership stays with the sender.'
  : outgoing ? 'Files you have shared with other users.' : 'Good things, all in one place.';
  $('collection-count').textContent = currentFiles.length;
  $('collection-status').textContent = demo
  ? received
    ? 'Sign in to see files shared with your account.'
    : outgoing ? 'Sign in to see files you have shared.' : ''
  : '';
$('collection-status').hidden = !(demo && (received || outgoing)); 
  $('total-files').replaceChildren(document.createTextNode(`${files.length} `));
  const small = document.createElement('small');
  small.textContent = 'files in your space';
  $('total-files').append(small);
  $('storage-used').textContent = bytes(files.reduce((sum, file) => sum + Number(file.size || 0), 0));
  $('file-count').textContent = files.length;
  $('showing-count').textContent = `Showing ${visible.length} of ${currentFiles.length} files`;
  $('empty-state').hidden = visible.length > 0;
  $('empty-state').querySelector('h3').textContent = query
  ? 'No matching files.'
  : received ? 'Nothing shared yet.' : outgoing ? 'No shares yet.' : 'A fresh start.';

$('empty-state').querySelector('p').textContent = query
  ? 'Try searching for a different filename.'
  : received
    ? 'Files shared with your username will appear here. Use Refresh to check again.'
    : outgoing
      ? 'Files you share with other users will appear here.'
      : 'Upload your first file and make this space yours.';
}

async function load({ quiet = false } = {}) {
  const targetCollection = collection;
  const session = generation, currentListing = ++listing;
  $('refresh').disabled = true;
  $('file-list').setAttribute('aria-busy', 'true');
  if (!quiet) message('Loading your files…');
  try {
    if (!demo) { 
       const endpoint = targetCollection === 'shared'
  ? '/shared-files'
  : targetCollection === 'outgoing' ? '/shared-by-me' : '/files';
const data = await (await request(endpoint)).json();

      if (session !== generation || currentListing !== listing) return;
      if (!Array.isArray(data) || data.some((file) => !file || file.id == null || typeof file.filename !== 'string')) {
        throw new Error('The API returned an unexpected file list. Please check the backend version.');
      }
    if (targetCollection === 'shared') {
  sharedFiles = data;
} else if (targetCollection === 'outgoing') {
  sharedByMe = data;
} else {
  files = data;
}
    }
    if (session !== generation || currentListing !== listing) return;
    render();
    if (!quiet) message('');
  } catch (error) {
    if (session === generation && currentListing === listing && !quiet) message(error.message, true);
    throw error;
  } finally {
    if (currentListing === listing || session !== generation) {
      $('refresh').disabled = false;
      $('file-list').setAttribute('aria-busy', 'false');
    }
  }
}


async function completeKeycloakLogin() {
  if (!keycloak.authenticated || !keycloak.idToken) return;

  const session = ++generation;
  $('keycloak-button').disabled = true;
  $('login-button').disabled = true;
  $('demo-button').disabled = true;
  message('Completing Keycloak sign-in…');

  try {
    const response = await request('/login/keycloak', {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${keycloak.idToken}`,
      },
    });

    const data = await response.json();
    if (session !== generation) return;

    if (typeof data.username !== 'string' || !data.username.trim()) {
      throw new Error('The API returned an unexpected login response.');
    }

    username = data.username;
    demo = false;
    $('password').value = '';
    files = [];
    sharedFiles = [];
    sharedByMe = [];
    collection = 'owned';
    sharing.reset();

    render();
    view(true);
    await load();
  } catch (error) {
    if (session === generation) message(error.message, true);
  } finally {
    $('keycloak-button').disabled = false;
    $('login-button').disabled = false;
    $('demo-button').disabled = false;
  }
}

async function completeKeycloakLink() {
  const challenge = sessionStorage.getItem('cloudspace_keycloak_link_challenge');

  if (!challenge || !keycloak.authenticated || !keycloak.idToken) return false;

  message('Linking your Cloud Storage account to Keycloak…');

  try {
    const response = await request('/account/keycloak/link', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Keycloak-ID-Token': keycloak.idToken,
      },
      body: JSON.stringify({ challenge }),
    });

    sessionStorage.removeItem('cloudspace_keycloak_link_challenge');
    message('Account linked. Completing sign-in…');
    await completeKeycloakLogin();
    return true;
  } catch (error) {
    sessionStorage.removeItem('cloudspace_keycloak_link_challenge');
    message(`Could not link Keycloak account: ${error.message}`, true);
    return true;
  }
}

$('link-keycloak-button').onclick = async () => {
  $('link-keycloak-button').disabled = true;

  try {
    const response = await request('/account/keycloak/challenge', {
      method: 'POST',
    });
    const data = await response.json();

    if (typeof data.challenge !== 'string' || !data.challenge) {
      throw new Error('The API returned an unexpected link challenge.');
    }

    sessionStorage.setItem('cloudspace_keycloak_link_challenge', data.challenge);

    await keycloak.login({
      redirectUri: window.location.origin + window.location.pathname,
    });
  } catch (error) {
    sessionStorage.removeItem('cloudspace_keycloak_link_challenge');
    message(`Could not start account linking: ${error.message}`, true);
    $('link-keycloak-button').disabled = false;
  }
};

$('keycloak-button').onclick = async () => {
  $('keycloak-button').disabled = true;
  try {
    await keycloak.login({
      redirectUri: window.location.origin + window.location.pathname,
    });
  } catch (error) {
    message(`Could not start Keycloak sign-in: ${error.message}`, true);
    $('keycloak-button').disabled = false;
  }
};

$('signup-button').onclick = async () => {
  $('signup-button').disabled = true;
  try {
    await keycloak.register({
      redirectUri: window.location.origin + window.location.pathname,
    });
  } catch (error) {
    message(`Could not start registration: ${error.message}`, true);
    $('signup-button').disabled = false;
  }
};

$('login-form').onsubmit = async (event) => {
  event.preventDefault();
  const session = ++generation;
  $('login-button').disabled = true;
  $('demo-button').disabled = true;
  message('Signing in…');
  try {
    const response = await request('/login', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: $('username').value.trim(), password: $('password').value }),
    });
    const data = await response.json();
    if (session !== generation) return;
    username = $('username').value.trim();
    $('password').value = '';
    demo = false;
    files = []; sharedFiles = []; sharedByMe = []; collection = 'owned'; sharing.reset();
    render();
    view(true);
    await load();
  } catch (error) {
    if (session === generation) message(error.message, true);
  } finally {
    $('login-button').disabled = false;
    $('demo-button').disabled = false;
  }
};

$('demo-button').onclick = () => {
  generation++;
  demo = true; username = 'Demo workspace';
  collection = 'owned'; sharedFiles = []; sharedByMe = []; sharing.reset();
  files = sample.map((file) => ({ ...file }));
  view(true); render(); message('');
};

$('logout').onclick = async () => {
  if (demo) { logout(); return; }
  const session = generation;
  $('logout').disabled = true;
  try {
    await request('/logout', { method: 'POST' });
    if (session === generation) {
      logout();
      if (keycloak.authenticated) {
        await keycloak.logout({ redirectUri: window.location.origin + window.location.pathname });
      }
    }
  } catch (error) {
    if (session === generation) message(`Could not revoke the server session. ${error.message} Try logging out again.`, true);
  } finally { $('logout').disabled = false; }
};
$('exit-demo').onclick = logout;
$('search').oninput = render;
$('refresh').onclick = () => load().catch(() => {});
async function selectCollection(next) {
  if ($('dashboard').hidden) return;
  listing++;
  collection = next;
  $('search').value = '';
  // Clear the previous result while refreshing so revoked shares are not stale.
  if (next === 'shared') sharedFiles = [];
  if (next === 'outgoing') sharedByMe = [];
  render();
  await load().catch(() => {});
}
$('owned-tab').onclick = () => selectCollection('owned');
$('shared-tab').onclick = () => selectCollection('shared');
$('shared-by-me-tab').onclick = () => selectCollection('outgoing');
$('all-files').onclick = () => selectCollection('owned');
$('upload-button').onclick = () => { if (!busy) { if (collection !== 'owned') { selectCollection('owned'); } $('file-input').click(); } };

$('file-input').onchange = async () => {
  const file = $('file-input').files[0];
  if (!file) return;
  if (!demo && !username) { logout(); return; }
  const session = generation;
  const form = new FormData();
  form.append(UPLOAD_FIELD, file);
  // Measure the actual multipart body; the backend limits the entire request.
  const body = new Response(form);
  const blob = await body.blob();
  if (session !== generation) return;
  if (blob.size > 10 * 1024 * 1024) {
    message('Choose a smaller file. The 10 MiB server limit includes upload form data.', true);
    $('file-input').value = '';
    return;
  }
  busy = true;
  $('upload-button').disabled = true;
  $('upload-button').textContent = 'Uploading…';
  message(`Uploading ${file.name}…`);
  try {
    if (demo) {
      files.unshift({ id: crypto.randomUUID(), filename: file.name, size: file.size, uploaded_at: new Date().toISOString(), blob: file });
      render();
      message('Added to the demo. This file is held in memory only.');
    } else {
      await request('/files', { method: 'POST', headers: { 'Content-Type': body.headers.get('Content-Type') }, body: blob });
      if (session !== generation) return;
      try {
        await load({ quiet: true });
        if (session === generation) message('Your file has been uploaded.');
      } catch (error) {
        if (session === generation) message(`Your file was uploaded, but the list could not be refreshed. Use Refresh; do not upload it again. ${error.message}`, true);
      }
    }
  } catch (error) {
    if (session === generation) message(error.message, true);
  } finally {
    busy = false;
    $('upload-button').disabled = false;
    resetUploadButton();
    $('file-input').value = '';
  }
};

async function download(file, button) {
  const session = generation;
  button.disabled = true;
  button.textContent = 'Downloading…';
  try {
    if (demo && !file.blob) {
      message('This is a sample file. Upload a file in the demo to try downloading its original contents.');
      return;
    }
    const blob = demo ? file.blob : await (await request(`/files/${encodeURIComponent(file.id)}`)).blob();
    if (session !== generation) return;
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = file.filename.replace(/[\\/\x00-\x1f]/g, '_');
    document.body.append(anchor);
    anchor.click();
    anchor.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    message('Your download has started.');
  } catch (error) {
    if (session === generation) message(error.message, true);
  } finally { button.disabled = false; resetDownloadButton(button); }
}

$('check-connection').onclick = async () => {
  const button = $('check-connection'), status = $('connection-status');
  button.disabled = true;
  status.textContent = 'Checking backend…';
  try {
    const health = await fetch(apiUrl('/health'), { redirect: 'error', signal: AbortSignal.timeout(10000) });
    if (!health.ok || (await health.json()).status !== 'ok') throw new Error('The backend health check did not succeed.');
    const protectedRoute = await fetch(apiUrl('/files'), { redirect: 'error', signal: AbortSignal.timeout(10000) });
    if (protectedRoute.status !== 401) throw new Error('Health responds, but the protected file API is not available as expected. Check that you are using the project backend.');
    status.textContent = 'Backend responds and requires login. Sign in with your existing test account to verify storage.';
  } catch {
    status.textContent = 'Backend connection is not verified. Start the Kubernetes port-forward or set API_UPSTREAM, then check again. Demo mode works independently.';
  } finally { button.disabled = false; }
};

view(false);

keycloak.init({
  pkceMethod: 'S256',
  checkLoginIframe: false,
}).then(async (authenticated) => {
  if (sessionStorage.getItem('cloudspace_keycloak_link_challenge') && authenticated) {
    return completeKeycloakLink();
  }

  if (await restoreSession()) return;

  if (authenticated) {
    return completeKeycloakLogin();
  }
}).catch((error) => {
  message(`Keycloak initialization failed: ${error.message}`, true);
});

$('toggle-password').onclick = () => {
  const showing = $('password').type === 'password';
  $('password').type = showing ? 'text' : 'password';
  $('toggle-password').setAttribute('aria-pressed', String(showing));
  $('toggle-password').setAttribute('aria-label', showing ? 'Hide password' : 'Show password');
};
