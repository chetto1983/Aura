/*
 * The pin picker of the cockpit's side panel. prepareArtifactHTML injects it right after the
 * runtime shim, only when the render URL carries ?annotate=1, and it stays inert until the
 * panel posts {type:'mode', on:true}. While comment mode is on, a click picks its target and a
 * drag past 8 px picks an area; the artifact's own handlers do not see either. The panel
 * numbers the picks and posts the list back, which is drawn as numbered markers. The panel draws
 * the open pin's box over this frame, so the picker tells it where that pin is.
 *
 * Protocol (every message carries source:'aura-annotate'):
 *   panel -> frame  {type:'mode', on}    {type:'pins', pins:[{n, selector?, rect}], active?}
 *   frame -> panel  {type:'pick', kind, selector?, tag?, text?, rect}   {type:'end'} on Escape
 *                   {type:'at', n, rect} where the active pin is   {type:'open', n} on its marker
 * rect is in page coordinates (scroll included), except in 'at': there it is the frame's.
 *
 * Ported from NousResearch/hermes-agent apps/desktop/src/lib/preview-annotate/in-page.ts at
 * fe8f6d84f0: the selector builder, the text rules and the marker look, with the secret-control
 * rule of apps/desktop/src/lib/preview-secret.ts. The text of a form control is its label or
 * placeholder, never its value.
 *
 * MIT License
 *
 * Copyright (c) 2025 Nous Research
 *
 * Permission is hereby granted, free of charge, to any person obtaining a copy
 * of this software and associated documentation files (the "Software"), to deal
 * in the Software without restriction, including without limitation the rights
 * to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
 * copies of the Software, and to permit persons to whom the Software is
 * furnished to do so, subject to the following conditions:
 *
 * The above copyright notice and this permission notice shall be included in all
 * copies or substantial portions of the Software.
 *
 * THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
 * IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
 * FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
 * AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
 * LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
 * OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
 * SOFTWARE.
 */
(function () {
  'use strict';

  var SOURCE = 'aura-annotate';
  // Real colors, not the cockpit's tokens: the guest page loads none of its CSS.
  var BLUE = '#2F80ED';
  var FILL = 'rgba(47, 128, 237, 0.14)';
  var MARKER = 22;
  var MARKER_OUT = 7;
  var BORDER = 2;
  // A finger's target around a marker's centre, as wide as the cockpit's own.
  var MARKER_REACH = 22;
  var DRAG = 8;
  var MAX_PINS = 20;
  var MAX_TEXT = 80;
  var TEXT_NODES = 2000;
  var SECRET_NAME = /key|token|secret|password|auth|session|credential|one-time-code/;

  // A second copy (an artifact that embeds a saved annotated page) would post every pick
  // twice. The key is a registered symbol, not a name: no artifact markup can preset it, and
  // the picker runs before any artifact script.
  var INSTALLED = Symbol.for('aura.annotate.picker');
  if (window[INSTALLED]) return;
  Object.defineProperty(window, INSTALLED, { value: true });

  var root = document.documentElement;
  var on = false;
  var drag = null;
  var swallowClick = false;
  var cursor = null;
  var pins = [];
  var active = null;
  var recent = new Map();
  var loose = null; // the latest pick with no selector: its element and the rect it was posted with
  var host = null;
  var layer = null;
  var hover = null;
  var marquee = null;

  var style = function (el, props) {
    Object.keys(props).forEach(function (name) {
      el.style.setProperty(name, props[name]);
    });
  };

  var finite = function (value) {
    return typeof value === 'number' && isFinite(value);
  };

  // A <form> answers to its controls' names: <input name="id"> shadows form.id, and a control
  // named tagName, getAttribute or children shadows those too. Every read of a page element
  // goes through the prototypes, which a control's name cannot reach.
  var nodeProp = function (name) {
    for (var proto = Element.prototype; proto; proto = Object.getPrototypeOf(proto)) {
      var found = Object.getOwnPropertyDescriptor(proto, name);
      if (found && found.get) return found.get;
    }
  };
  var GETTERS = {};
  ['tagName', 'id', 'children', 'parentElement', 'parentNode', 'firstChild', 'nextSibling',
    'nodeType', 'nodeValue', 'isConnected'].forEach(function (name) { GETTERS[name] = nodeProp(name); });
  var read = function (node, name) {
    return GETTERS[name].call(node);
  };
  var attr = function (el, name) {
    return Element.prototype.getAttribute.call(el, name);
  };
  var hasAttr = function (el, name) {
    return Element.prototype.hasAttribute.call(el, name);
  };

  var viewBox = function (el) {
    var r = Element.prototype.getBoundingClientRect.call(el);
    return { x: r.left, y: r.top, width: r.width, height: r.height };
  };

  var shift = function (rect, sign) {
    var x = window.scrollX || 0;
    var y = window.scrollY || 0;
    return { x: rect.x + sign * x, y: rect.y + sign * y, width: rect.width, height: rect.height };
  };

  var place = function (el, rect) {
    style(el, {
      left: rect.x + 'px',
      top: rect.y + 'px',
      width: Math.max(1, rect.width) + 'px',
      height: Math.max(1, rect.height) + 'px'
    });
  };

  var cssEscape = function (value) {
    if (window.CSS && window.CSS.escape) return window.CSS.escape(value);
    return value.replace(/([^\w-])/g, '\\$1');
  };

  var sameTagIndex = function (node) {
    var parent = read(node, 'parentElement');
    if (!parent) return 0;
    var tag = read(node, 'tagName');
    var same = Array.prototype.filter.call(read(parent, 'children'), function (child) {
      return read(child, 'tagName') === tag;
    });
    return same.length > 1 ? same.indexOf(node) + 1 : 0;
  };

  // The document answers to its named forms and images as a form does to its controls.
  var query = function (selector) {
    try {
      return Document.prototype.querySelector.call(document, selector);
    } catch (e) {
      return null;
    }
  };

  // A selector the agent reads must name one element: the first match is not enough, as the
  // first of several identical cards would match them all.
  var onlyMatch = function (selector, el) {
    try {
      var found = Document.prototype.querySelectorAll.call(document, selector);
      return found.length === 1 && found[0] === el;
    } catch (e) {
      return false;
    }
  };

  // The panel clips a selector at this length (PIN_CAPS.selector); one cut short may no longer
  // parse, so the picker fits it itself.
  var MAX_SELECTOR = 180;

  // The structural pass skips ids: a page can repeat one, and only tag:nth-of-type up to body
  // then names an element under the second copy.
  var step = function (node, classed) {
    var id = classed ? read(node, 'id') : '';
    var anchor = id ? '#' + cssEscape(id) : '';
    if (anchor && anchor.length <= MAX_SELECTOR) return { sel: anchor, anchor: true };
    var sel = read(node, 'tagName').toLowerCase();
    if (classed) {
      var classes = (attr(node, 'class') || '').trim().split(/\s+/).filter(Boolean).slice(0, 2);
      sel += classes.map(function (name) { return '.' + cssEscape(name); }).join('');
    }
    var index = sameTagIndex(node);
    return { sel: index ? sel + ':nth-of-type(' + index + ')' : sel, anchor: false };
  };

  // Climbs from el one level at a time and stops at the first path that finds el and nothing
  // else; an id or body ends the climb. Repeated cards look alike for several levels under the one that
  // tells them apart (a section:nth-of-type(k) above div > svg > g > g > rect).
  var climb = function (el, classed) {
    var path = '';
    for (var node = el; node && read(node, 'nodeType') === 1; node = read(node, 'parentElement')) {
      var level = step(node, classed);
      path = path ? level.sel + '>' + path : level.sel;
      if (path.length > MAX_SELECTOR) return null;
      if (onlyMatch(path, el)) return path;
      if (level.anchor || read(node, 'tagName').toLowerCase() === 'body') return null;
    }
    return null;
  };

  // A path that does not fit with its classes is tried with tag:nth-of-type alone, which is
  // shorter and as exact. A pick no fitting path names alone goes without a selector.
  var cssPath = function (el) {
    return climb(el, true) || climb(el, false);
  };

  var clip = function (text) {
    var flat = String(text).replace(/\s+/g, ' ').trim();
    return flat.length > MAX_TEXT ? flat.slice(0, MAX_TEXT - 1) + '\u2026' : flat;
  };

  var tagOf = function (el) {
    return read(el, 'tagName').toLowerCase();
  };

  var isControl = function (el) {
    var tag = tagOf(el);
    return tag === 'input' || tag === 'textarea' || tag === 'select';
  };

  // What a text walk never reads: a form control (a textarea's text and a select's options are
  // its contents), a node the page marks secret, and the parts of a page that are not text.
  var unread = function (el) {
    var tag = tagOf(el);
    return isControl(el) || tag === 'script' || tag === 'style' || tag === 'template' ||
      hasAttr(el, 'data-secret') || SECRET_NAME.test((attr(el, 'autocomplete') || '').toLowerCase());
  };

  // Bounded like Hermes's textOf: a huge subtree costs a fixed number of nodes.
  var textOf = function (node) {
    for (var up = read(node, 'parentElement'); up; up = read(up, 'parentElement')) {
      if (unread(up)) return '';
    }
    var text = '';
    var budget = TEXT_NODES;
    var at = node;
    while (at && budget-- > 0 && text.length <= MAX_TEXT * 4) {
      if (read(at, 'nodeType') === 3) text += read(at, 'nodeValue') || '';
      var next = read(at, 'nodeType') === 1 && unread(at) ? null : read(at, 'firstChild');
      while (!next && at && at !== node) {
        next = read(at, 'nextSibling');
        if (!next) at = read(at, 'parentNode');
      }
      at = next;
    }
    return clip(text);
  };

  var labelOf = function (el) {
    var aria = attr(el, 'aria-label');
    if (aria && aria.trim()) return clip(aria);
    var labels = el.labels;
    var label = labels && labels.length ? textOf(labels[0]) : '';
    return label || clip(attr(el, 'placeholder') || attr(el, 'title') || '');
  };

  var post = function (message) {
    message.source = SOURCE;
    // An opaque origin cannot name the cockpit's; frame-ancestors 'self' already fixes who the
    // parent is.
    window.parent.postMessage(message, '*');
  };

  var outline = function () {
    var el = document.createElement('div');
    style(el, {
      position: 'fixed',
      background: FILL,
      border: BORDER + 'px solid ' + BLUE,
      'border-radius': '4px',
      'box-shadow': '0 0 0 1px ' + BLUE + ', 0 8px 24px rgba(15, 23, 42, 0.18)',
      'box-sizing': 'border-box',
      'pointer-events': 'none'
    });
    return el;
  };

  var marker = function (n) {
    var mark = document.createElement('div');
    mark.setAttribute('data-annotate-marker', String(n));
    mark.textContent = String(n);
    style(mark, {
      position: 'absolute',
      width: MARKER + 'px',
      height: MARKER + 'px',
      display: 'grid',
      'place-content': 'center',
      background: BLUE,
      border: '2px solid #fff',
      'border-radius': '999px',
      'box-shadow': '0 2px 8px rgba(15, 23, 42, 0.28)',
      color: '#fff',
      font: "700 11px/1 -apple-system, 'Segoe UI', sans-serif",
      'letter-spacing': '0',
      'pointer-events': 'none',
      'z-index': '2'
    });
    return mark;
  };

  // The page may have removed the host; a fresh one then takes the pins' outlines along.
  var mount = function () {
    if (!host || !host.isConnected) buildHost();
    pins.forEach(function (pin) { layer.appendChild(pin.wrap); });
  };

  var buildHost = function () {
    host = document.createElement('aura-annotate');
    host.setAttribute('aria-hidden', 'true');
    style(host, {
      position: 'fixed',
      inset: '0',
      display: 'block',
      margin: '0',
      padding: '0',
      border: '0',
      background: 'transparent',
      'pointer-events': 'none',
      'z-index': '2147483000'
    });
    var shadow = host.attachShadow({ mode: 'open' });
    layer = document.createElement('div');
    hover = outline();
    style(hover, { display: 'none', background: 'transparent', 'box-shadow': '0 0 0 1px ' + BLUE, opacity: '0.85' });
    marquee = document.createElement('div');
    style(marquee, {
      position: 'fixed',
      display: 'none',
      background: FILL,
      border: '1.5px dashed ' + BLUE,
      'border-radius': '2px',
      'pointer-events': 'none'
    });
    shadow.appendChild(layer);
    shadow.appendChild(hover);
    shadow.appendChild(marquee);
    root.appendChild(host);
  };

  var dropHostWhenIdle = function () {
    if (on || pins.length || !host) return;
    host.remove();
    host = null;
  };

  var boxOf = function (pin) {
    return pin.el && read(pin.el, 'isConnected') ? viewBox(pin.el) : shift(pin.rect, -1);
  };

  // Where a marker's centre stands on one axis: clear of the part's first letters, in the window.
  var markerCentre = function (edge) {
    return edge < 0 ? edge : Math.max(edge - MARKER_OUT, MARKER / 2);
  };

  var draw = function () {
    pins.forEach(function (pin) {
      var box = boxOf(pin);
      place(pin.wrap, box);
      style(pin.mark, {
        left: markerCentre(box.x) - box.x - BORDER - MARKER / 2 + 'px',
        top: markerCentre(box.y) - box.y - BORDER - MARKER / 2 + 'px'
      });
      if (pin.n === active) post({ type: 'at', n: pin.n, rect: box });
    });
  };

  // The open pin's part, back in sight if the phone's keyboard or its row in the panel left it out.
  var reveal = function () {
    var open = pins.find(function (pin) { return pin.n === active && pin.el; });
    if (open) Element.prototype.scrollIntoView.call(open.el, { block: 'nearest', inline: 'nearest' });
  };

  // The nearest one: two markers can stand closer than a finger.
  var markerAt = function (event) {
    var found = null;
    var best = event.pointerType === 'mouse' ? MARKER / 2 : MARKER_REACH;
    pins.forEach(function (pin) {
      var box = boxOf(pin);
      var away = Math.max(Math.abs(event.clientX - markerCentre(box.x)), Math.abs(event.clientY - markerCentre(box.y)));
      if (away > best) return;
      best = away;
      found = pin;
    });
    return found;
  };

  var sameRect = function (a, b) {
    return a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height;
  };

  // A new pin with no selector at the rect of the latest selector-less pick is that pick.
  var takeLoose = function (pin) {
    if (!loose || !sameRect(pin.rect, loose.rect) || !read(loose.el, 'isConnected')) return null;
    var el = loose.el;
    loose = null;
    return el;
  };

  // A number is used again once its pin is gone: the place is what makes it the same pin.
  var samePin = function (a, b) {
    return a.selector === b.selector && sameRect(a.rect, b.rect);
  };

  // The element a pin points at: the one this pin already had, else the one just picked under
  // the same selector (or with none, at the same rect), else what the selector finds now. A pin
  // that finds nothing stays at its rect.
  var resolve = function (pin, previous) {
    if (previous && previous.el && read(previous.el, 'isConnected')) return previous.el;
    if (!pin.selector) return previous ? null : takeLoose(pin);
    var picked = recent.get(pin.selector);
    if (picked && read(picked, 'isConnected')) return picked;
    return query(pin.selector);
  };

  var validPin = function (raw) {
    return raw && typeof raw === 'object' && finite(raw.n) && raw.rect && typeof raw.rect === 'object' &&
      finite(raw.rect.x) && finite(raw.rect.y) && finite(raw.rect.width) && finite(raw.rect.height) &&
      (raw.selector === undefined || typeof raw.selector === 'string');
  };

  var showPins = function (list, open) {
    active = finite(open) ? open : null;
    var previous = new Map(pins.map(function (pin) { return [pin.n, pin]; }));
    pins.forEach(function (pin) { pin.wrap.remove(); });
    pins = [];
    list.filter(validPin).slice(0, MAX_PINS).forEach(function (raw) {
      var pin = {
        n: raw.n,
        selector: raw.selector,
        rect: { x: raw.rect.x, y: raw.rect.y, width: raw.rect.width, height: raw.rect.height },
        wrap: outline(),
        mark: marker(raw.n)
      };
      var before = previous.get(pin.n);
      pin.el = resolve(pin, before && samePin(before, pin) ? before : null);
      pin.wrap.setAttribute('data-annotate-pin', String(pin.n));
      pin.wrap.appendChild(pin.mark);
      pins.push(pin);
    });
    if (pins.length) {
      mount();
      reveal();
      draw();
    }
    // A pick this echo left out was dropped by the panel (past 20, or posted as comment mode
    // ended), or a later echo finds it by its selector, which found the picked element.
    recent.clear();
    loose = null;
    dropHostWhenIdle();
  };

  var hide = function (el) {
    if (el) style(el, { display: 'none' });
  };

  var setMode = function (next) {
    if (next === on) return;
    on = next;
    drag = null;
    swallowClick = false;
    if (on) {
      mount();
      cursor = root.style.getPropertyValue('cursor');
      root.style.setProperty('cursor', 'crosshair');
      return;
    }
    hide(hover);
    hide(marquee);
    if (cursor) root.style.setProperty('cursor', cursor);
    else root.style.removeProperty('cursor');
    dropHostWhenIdle();
  };

  var swallow = function (event) {
    event.preventDefault();
    event.stopImmediatePropagation();
  };

  var pickable = function (target) {
    return target && read(target, 'nodeType') === 1 && target !== root && target !== document.body;
  };

  // Capture listeners on window, registered before any artifact script exists: they run first,
  // and stopImmediatePropagation keeps every later listener, the page's own, from firing.
  window.addEventListener('mousedown', function (event) {
    if (!on) return;
    swallow(event);
    swallowClick = false;
    if (event.button !== 0) return;
    drag = { x: event.clientX, y: event.clientY };
    // preventDefault keeps focus where it was; Escape must still reach this frame.
    window.focus();
  }, true);

  window.addEventListener('mousemove', function (event) {
    if (!on) return;
    if (drag) {
      swallow(event);
      var width = Math.abs(event.clientX - drag.x);
      var height = Math.abs(event.clientY - drag.y);
      hide(hover);
      if (width <= DRAG && height <= DRAG) return;
      style(marquee, { display: 'block' });
      place(marquee, { x: Math.min(drag.x, event.clientX), y: Math.min(drag.y, event.clientY), width: width, height: height });
      return;
    }
    if (!pickable(event.target)) {
      hide(hover);
      return;
    }
    style(hover, { display: 'block' });
    place(hover, viewBox(event.target));
  }, true);

  window.addEventListener('mouseup', function (event) {
    if (!on) return;
    swallow(event);
    var start = drag;
    drag = null;
    hide(marquee);
    if (!start) return;
    var width = Math.abs(event.clientX - start.x);
    var height = Math.abs(event.clientY - start.y);
    if (width <= DRAG && height <= DRAG) return;
    // The browser follows this mouseup with a click on the common ancestor: it is not a pick.
    swallowClick = true;
    post({
      type: 'pick',
      kind: 'area',
      rect: shift({ x: Math.min(start.x, event.clientX), y: Math.min(start.y, event.clientY), width: width, height: height }, 1)
    });
  }, true);

  window.addEventListener('click', function (event) {
    if (!on) return;
    swallow(event);
    if (swallowClick) {
      swallowClick = false;
      return;
    }
    var marked = markerAt(event);
    if (marked) {
      post({ type: 'open', n: marked.n });
      return;
    }
    var target = event.target;
    if (!pickable(target)) return;
    var pick = {
      type: 'pick',
      kind: 'element',
      tag: tagOf(target),
      text: isControl(target) ? labelOf(target) : textOf(target),
      rect: shift(viewBox(target), 1)
    };
    var selector = cssPath(target);
    if (selector) {
      pick.selector = selector;
      recent.set(selector, target);
    } else {
      loose = { el: target, rect: pick.rect };
    }
    post(pick);
  }, true);

  // Pointer and touch events precede the mouse events: the page's own handlers for them are
  // kept out too. No preventDefault here, which would cancel the mouse events the picker reads
  // and, on a touch screen, the scroll.
  ['pointerdown', 'pointerup', 'touchstart', 'touchend', 'dblclick', 'auxclick',
    'contextmenu'].forEach(function (type) {
    window.addEventListener(type, function (event) {
      if (on) event.stopImmediatePropagation();
    }, true);
  });

  window.addEventListener('keydown', function (event) {
    if (!on || event.key !== 'Escape') return;
    // The panel decides what ends, an open box or the mode, and says so.
    swallow(event);
    post({ type: 'end' });
  }, true);

  // The panel is the frame's parent; a message from anywhere else, this window included, is
  // not the panel. Opened as a top-level page the picker never turns on.
  window.addEventListener('message', function (event) {
    if (window.parent === window || event.source !== window.parent) return;
    var data = event.data;
    if (!data || typeof data !== 'object' || data.source !== SOURCE) return;
    if (data.type === 'mode') setMode(data.on === true);
    else if (data.type === 'pins' && Array.isArray(data.pins)) showPins(data.pins, data.active);
  });

  // Capture: an inner scroller's scroll event does not bubble to window. A scroll moves the page
  // under a still mouse, so the hover outline would mark what was there before.
  window.addEventListener('scroll', function () {
    hide(hover);
    draw();
  }, true);
  window.addEventListener('resize', function () { reveal(); draw(); });
})();
