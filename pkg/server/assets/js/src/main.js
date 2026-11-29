/* Copyright 2025 Dnote Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

var dropdownTriggerEls = document.querySelectorAll('.dropdown-trigger');

function setOpen(trigger, open) {
  var content = trigger.parentElement.querySelector('.dropdown-content');
  if (!content) return;

  content.classList.toggle('show', open);
  trigger.setAttribute('aria-expanded', open ? 'true' : 'false');
}

function closeAll(except) {
  dropdownTriggerEls.forEach(function (trigger) {
    if (trigger !== except) setOpen(trigger, false);
  });
}

dropdownTriggerEls.forEach(function (trigger) {
  trigger.addEventListener('click', function (e) {
    e.stopPropagation();
    var isOpen = trigger.getAttribute('aria-expanded') === 'true';
    closeAll(trigger);
    setOpen(trigger, !isOpen);
  });
});

// Close dropdowns on a click outside them or on Escape.
document.addEventListener('click', function (e) {
  if (!e.target.closest('.dropdown-content')) closeAll();
});

document.addEventListener('keydown', function (e) {
  if (e.key === 'Escape') closeAll();
});

// Close dropdowns when the browser restores the page on back or forward.
window.addEventListener('pageshow', function (e) {
  if (e.persisted) closeAll();
});

// Ask before submitting a form that has a data-confirm message.
document.addEventListener('submit', function (e) {
  var message = e.target.getAttribute && e.target.getAttribute('data-confirm');
  if (message && !window.confirm(message)) e.preventDefault();
});

// Show note times in the browser's time zone.
var localTimeFormat = new Intl.DateTimeFormat(undefined, {
  year: 'numeric',
  month: 'short',
  day: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
});
document.querySelectorAll('time.local-time').forEach(function (el) {
  var date = new Date(el.getAttribute('datetime'));
  if (!isNaN(date)) el.textContent = localTimeFormat.format(date);
});

// Show or hide the books past the first ones.
document.querySelectorAll('.book-list-toggle').forEach(function (button) {
  var list = document.getElementById(button.getAttribute('aria-controls'));
  button.addEventListener('click', function () {
    var open = button.getAttribute('aria-expanded') !== 'true';
    list.hidden = !open;
    button.setAttribute('aria-expanded', open ? 'true' : 'false');
    button.textContent = button.getAttribute(open ? 'data-open-text' : 'data-closed-text');
  });
});
