// The staff pages' one script. Every page is whole without it: what it adds
// is asked for by an attribute on the element it serves, and a page that
// carries none of them gets nothing.
//
//   data-live="5"    the element is asked for again every five seconds
//   data-tail        and its text only grows: what is new is added at its end
//   data-confirm     a button's question, asked before its form is sent
//   data-copy="id"   a button that copies the text of that element
//   data-guard       a form whose changes are not left behind unasked

const PATIENCE = 10_000; // before a request is given up
const SAID = 2_000; // how long a button says what it did

// A page says by this class what only the script can do.
document.documentElement.classList.add('scripted');

// The live elements. They come from the page itself, asked for again: the
// server has no second way of saying what a page holds. Each is replaced by
// the element of the same id, and one that left the page leaves this one.
const live = () => document.querySelectorAll('[data-live][id]');

function follow() {
  const waits = [...live()].map((element) => Number(element.dataset.live) || 30);
  if (waits.length) setTimeout(async () => (await look()) && follow(), Math.min(...waits) * 1000);
}

// One look. It answers whether there is a point in another.
async function look() {
  // Nobody reads a page that is not shown, and nothing changes under a
  // question that is being asked.
  if (document.hidden || dialog.open) return true;
  let response;
  let text;
  try {
    response = await fetch(location.href, { cache: 'no-store', signal: AbortSignal.timeout(PATIENCE) });
    text = await response.text();
  } catch {
    return true; // no answer: the next look finds the service again
  }
  // An address that cannot be asked again is not followed. A server that is
  // starting again is.
  if (!response.ok) return response.status >= 500;
  const fresh = new DOMParser().parseFromString(text, 'text/html');
  const script = fresh.querySelector('script')?.getAttribute('src');
  // The same release's page, for someone who is still signed in: its live
  // elements are renewed, and while one is left there is another look.
  if (!response.redirected && new URL(script, location).href === import.meta.url) {
    for (const old of live()) swap(old, fresh.getElementById(old.id));
    if (live().length) return true;
  }
  // Signed out, another release's page, or nothing left to wait for: the
  // address is shown once more, whole.
  location.replace(response.url);
  return false;
}

function swap(old, now) {
  if (!now) return old.remove();
  if (!('tail' in old.dataset)) return old.isEqualNode(now) || old.replaceWith(now);
  const had = old.textContent;
  const has = now.textContent;
  if (has !== had) {
    // The box is laid out from its end, so it stays at the newest line by
    // itself. A reader who scrolled back keeps their place, counted from
    // the top, which is what does not move when text is added.
    const box = old.parentElement;
    const place = box.scrollTop && box.scrollHeight + box.scrollTop;
    if (has.startsWith(had)) old.append(has.slice(had.length));
    else old.textContent = has;
    if (place) box.scrollTop = place - box.scrollHeight;
  }
  if ('live' in now.dataset) old.dataset.live = now.dataset.live;
  else delete old.dataset.live;
}

// The layout's one dialog asks every question. Cancel comes first in it, so
// that it is what Enter and Escape choose.
const dialog = document.querySelector('dialog');
let answered = null; // the form whose question was just answered with yes

follow();

document.addEventListener('submit', (event) => {
  const form = event.target;
  const button = event.submitter;
  if (button?.dataset.confirm && answered !== form) {
    event.preventDefault();
    dialog.querySelector('p').textContent = button.dataset.confirm;
    dialog.querySelector('.danger').textContent = button.textContent.trim();
    dialog.returnValue = '';
    dialog.onclose = () => {
      if (dialog.returnValue !== 'yes') return;
      answered = form;
      form.requestSubmit(button);
    };
    dialog.showModal();
    return;
  }
  answered = null;
  if ('guard' in form.dataset) removeEventListener('beforeunload', ask);
});

// A changed form is not left behind unasked: by a link, by the window's
// close, or by another form's button on the same page.
const ask = (event) => event.preventDefault();

document.addEventListener('input', (event) => {
  if (event.target.form && 'guard' in event.target.form.dataset) addEventListener('beforeunload', ask);
});

document.addEventListener('click', async (event) => {
  const button = event.target.closest?.('[data-copy]');
  const from = button && document.getElementById(button.dataset.copy);
  if (!from) return;
  try {
    await navigator.clipboard.writeText(from.value ?? from.textContent);
  } catch {
    return; // the browser did not allow it, and the text is still there to select
  }
  const label = button.querySelector('span');
  label.textContent = 'Copied';
  setTimeout(() => (label.textContent = 'Copy'), SAID);
});
