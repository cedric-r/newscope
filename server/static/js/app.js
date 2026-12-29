// Reset the add-feed form after a successful HTMX submission.
document.addEventListener('htmx:afterRequest', function(evt) {
    const form = evt.detail && evt.detail.elt;
    if (!form || form.tagName !== 'FORM' || form.getAttribute('hx-post') !== '/api/v1/feeds') return;
    if (!evt.detail.xhr || evt.detail.xhr.status !== 200) return;

    form.reset();
    const addForm = document.getElementById('add-feed-form');
    if (addForm) addForm.style.display = 'none';
    const noFeeds = document.querySelector('.no-feeds');
    if (noFeeds) noFeeds.remove();
});
