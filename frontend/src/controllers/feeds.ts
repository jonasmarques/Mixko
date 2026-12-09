import { esc, linkify, renderProfileLink } from '../utils/helpers';
import { state } from '../config/state';
import { announcePolite, announceAssertive, isWindowActive } from '../utils/a11y';
import { confirmDialog, promptDialog } from '../utils/dialog';
import { switchTab } from './tabs';
import { openTrendLink } from './link_router';
import { createListArticle } from '../components/list';
import { formatPostDate } from '../utils/format';
import { i18n } from '../utils/i18n';
import { TrendDTO, ProfileDTO } from '../types/dto';

interface SavedFeedItem {
    uri: string;
    cid?: string;
    displayName: string;
    creator?: string;
    pinned: boolean;
}

export async function loadFeedsTab() {
    const container = document.getElementById('feed-list') as HTMLDivElement;
    if (!container) return;

    // Check if search input element exists before resetting innerHTML to preserve typed query
    const existingInput = document.getElementById('discover-feed-search-input') as HTMLInputElement | null;
    if (existingInput) {
        state.discoverFeedSearchQuery = existingInput.value;
    }

    container.setAttribute('aria-busy', 'true');
    container.innerHTML = `<div style="padding: 20px;">${i18n.t('feeds.loading')}</div>`;
    
    // Setup tabs
    ['saved', 'lists', 'discover', 'suggestedFeeds', 'trending', 'suggested'].forEach(mode => {
        const btn = document.getElementById(`ftab-${mode}`);
        if (btn) {
            const isActive = state.feedsTabMode === mode;
            btn.setAttribute('aria-selected', isActive ? 'true' : 'false');
            btn.setAttribute('tabindex', isActive ? '0' : '-1');
            btn.style.fontWeight = isActive ? 'bold' : 'normal';
            btn.onclick = () => {
                if (state.feedsTabMode !== mode) {
                    state.feedsTabMode = mode as 'saved' | 'lists' | 'discover' | 'suggestedFeeds' | 'trending' | 'suggested';
                    loadFeedsTab();
                }
            };
        }
    });

    state.currentPosts = [];

    // Always fetch latest saved feeds first so state.savedFeeds is up-to-date across all sub-tabs
    try {
        const savedRes = await window.go.services.FeedService.GetSavedFeeds();
        state.savedFeeds = savedRes || [];
    } catch (e) {
        console.warn("Failed to fetch saved feeds:", e);
    }

    try {
        if (state.feedsTabMode === 'saved') {
            container.innerHTML = '';
            
            // Render default "Seguindo" (Following) home timeline feed item
            const followingDiv = document.createElement('article');
            followingDiv.classList.add('post-item');
            followingDiv.setAttribute('role', 'article');
            followingDiv.setAttribute('tabindex', '0');
            followingDiv.dataset.index = state.currentPosts.length.toString();
            followingDiv.dataset.uri = "";
            followingDiv.innerHTML = `
                <h3>${i18n.t('feeds.followingMain')}</h3>
                <small>${i18n.t('feeds.followingDesc')}</small>
                <div class="actions" style="margin-top: 10px; display:flex; gap:10px;">
                    <button class="btn-open-feed" data-uri="">${i18n.t('feeds.openFeed')}</button>
                </div>
            `;
            followingDiv.querySelector('.btn-open-feed')?.addEventListener('click', (e) => {
                e.stopPropagation();
                state.currentFeedUri = "";
                switchTab('timeline');
                announcePolite(i18n.t('feeds.mainFeedLoaded'));
            });
            followingDiv.addEventListener('click', () => {
                state.currentFeedUri = "";
                switchTab('timeline');
                announcePolite(i18n.t('feeds.mainFeedLoaded'));
            });
            followingDiv.addEventListener('keydown', (e) => {
                if (e.key === 'Enter') {
                    e.preventDefault();
                    state.currentFeedUri = "";
                    switchTab('timeline');
                }
            });
            followingDiv.addEventListener('focus', () => {
                const idx = parseInt(followingDiv.dataset.index || "-1");
                if (!isNaN(idx) && idx >= 0) {
                    state.focusedPostIndex = idx;
                }
            });
            container.appendChild(followingDiv);
            state.currentPosts.push(followingDiv);

            if (state.savedFeeds.length > 0) {
                state.savedFeeds.forEach((feed: SavedFeedItem, index: number) => {
                    const div = document.createElement('article');
                    div.classList.add('post-item');
                    div.setAttribute('role', 'article');
                    div.setAttribute('tabindex', '0');
                    div.dataset.index = state.currentPosts.length.toString();
                    div.dataset.uri = feed.uri;
                    const shortcutBadge = index < 9 ? ` <strong>(Atalho: Alt+Shift+${index + 1})</strong>` : '';
                    const pinnedBadge = feed.pinned ? i18n.t('feeds.pinnedBadge') : '';
                    const pinBtnLabel = feed.pinned ? i18n.t('feeds.unpin') : i18n.t('feeds.pin');
                    const creatorHtml = feed.creator ? renderProfileLink(feed.creator) : '';
                    div.innerHTML = `
                        <h3>${esc(feed.displayName)}${pinnedBadge}</h3>
                        <small>${i18n.t('feeds.createdBy', { creator: creatorHtml })}${shortcutBadge}</small>
                        <div class="actions" style="margin-top: 10px; display:flex; gap:10px; flex-wrap:wrap;">
                            <button class="btn-open-feed" data-uri="${feed.uri}">${i18n.t('feeds.openFeed')}</button>
                            <button class="btn-feed-details" data-uri="${esc(feed.uri)}">${esc(i18n.t('v24.feedDetailsBtn'))}</button>
                            <button class="btn-pin-feed" data-uri="${feed.uri}" data-pinned="${feed.pinned ? '1' : '0'}">${pinBtnLabel}</button>
                            <button class="btn-remove-feed" data-uri="${feed.uri}" style="background:#d32f2f; color:#fff; border:none; border-radius:4px; padding:4px 8px;">${i18n.t('feeds.remove')}</button>
                        </div>
                    `;
                    div.querySelector('.btn-open-feed')?.addEventListener('click', (e) => {
                        e.stopPropagation();
                        state.currentFeedUri = feed.uri;
                        switchTab('timeline');
                        announcePolite(i18n.t('feeds.feedLoaded', { displayName: feed.displayName }));
                    });
                    div.querySelector('.btn-feed-details')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        try {
                            const info = await window.go.services.FeedService.GetFeedGenerator(feed.uri);
                            if (info) {
                                const msg = i18n.t('v24.feedDetailsSummary', {
                                    name: info.displayName || feed.displayName,
                                    creator: info.creator || feed.creator || '',
                                    likes: String(info.likeCount || 0),
                                    online: info.isOnline ? i18n.t('v24.yes') : i18n.t('v24.no'),
                                    interactions: info.acceptsInteractions ? i18n.t('v24.yes') : i18n.t('v24.no'),
                                    desc: info.description || i18n.t('feeds.noDescription'),
                                });
                                await promptDialog(msg, info.uri || feed.uri, i18n.t('v24.feedDetailsBtn'));
                            }
                        } catch (err: unknown) {
                            announceAssertive(String(err));
                        }
                    });
                    div.querySelector('.btn-pin-feed')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        const isPinned = feed.pinned;
                        const allSavedUris = state.savedFeeds.map((f: SavedFeedItem) => f.uri);
                        const currentPinned = state.savedFeeds.filter((f: SavedFeedItem) => f.pinned && f.uri !== feed.uri).map((f: SavedFeedItem) => f.uri);
                        const newPinned = isPinned ? currentPinned : [...currentPinned, feed.uri];
                        try {
                            await window.go.services.SocialService.UpdateSavedFeeds(newPinned, allSavedUris);
                            announceAssertive(isPinned ? i18n.t('feeds.feedUnpinned', { displayName: feed.displayName }) : i18n.t('feeds.feedPinned', { displayName: feed.displayName }));
                            loadFeedsTab();
                        } catch (err) {
                            announceAssertive(i18n.t('feeds.feedUpdateError'));
                        }
                    });
                    div.querySelector('.btn-remove-feed')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        if (await confirmDialog(i18n.t('feeds.confirmRemove', { displayName: feed.displayName }), i18n.t('feeds.removeFeedTitle'))) {
                            const newSaved = state.savedFeeds.filter((f: SavedFeedItem) => f.uri !== feed.uri).map((f: SavedFeedItem) => f.uri);
                            const newPinned = state.savedFeeds.filter((f: SavedFeedItem) => f.pinned && f.uri !== feed.uri).map((f: SavedFeedItem) => f.uri);
                            try {
                                await window.go.services.SocialService.UpdateSavedFeeds(newPinned, newSaved);
                                announceAssertive(i18n.t('feeds.feedRemoved'));
                                loadFeedsTab();
                            } catch (err) {
                                announceAssertive(i18n.t('feeds.feedUpdateError'));
                            }
                        }
                    });
                    div.addEventListener('click', () => {
                        state.currentFeedUri = feed.uri;
                        switchTab('timeline');
                        announcePolite(i18n.t('feeds.feedLoaded', { displayName: feed.displayName }));
                    });
                    div.addEventListener('keydown', (e) => {
                        if (e.key === 'Enter') {
                            e.preventDefault();
                            state.currentFeedUri = feed.uri;
                            switchTab('timeline');
                        }
                    });
                    div.addEventListener('focus', () => {
                        const idx = parseInt(div.dataset.index || "-1");
                        if (!isNaN(idx) && idx >= 0) {
                            state.focusedPostIndex = idx;
                        }
                    });
                    container.appendChild(div);
                    state.currentPosts.push(div);
                });
                announcePolite(i18n.t('feeds.availableFeeds', { count: (state.savedFeeds.length + 1).toString() }));
            }
        } else if (state.feedsTabMode === 'lists') {
            const res = await window.go.services.SocialService.GetActorLists(state.loggedInHandle, "");
            container.innerHTML = '';
            if (res && res.lists && res.lists.length > 0) {
                res.lists.forEach((list: any) => {
                    const article = createListArticle(list, {
                        onRefresh: () => loadFeedsTab(),
                        targetContainerId: 'feed-list',
                        onBack: () => loadFeedsTab()
                    });
                    container.appendChild(article);
                    state.currentPosts.push(article);
                });
                announcePolite(i18n.t('feeds.listsLoaded', { count: res.lists.length.toString() }));
            } else {
                container.innerHTML = `<p>${i18n.t('feeds.noListFound')}</p>`;
            }
        } else if (state.feedsTabMode === 'discover') {
            const query = state.discoverFeedSearchQuery || "";
            const res = await window.go.services.FeedService.GetPopularFeedGenerators("", query);
            container.innerHTML = `
                <div style="margin-bottom: 15px; display: flex; gap: 10px;">
                    <input type="search" id="discover-feed-search-input" placeholder="${i18n.t('feeds.searchFeedsPlaceholder')}" value="${esc(query)}" style="flex:1; padding:6px;" />
                    <button type="button" id="btn-search-discover-feeds" style="padding:6px 12px;">${i18n.t('feeds.searchFeedsBtn')}</button>
                </div>
                <div id="discover-feeds-list"></div>
            `;

            const triggerSearch = () => {
                const searchInput = document.getElementById('discover-feed-search-input') as HTMLInputElement;
                state.discoverFeedSearchQuery = searchInput ? searchInput.value.trim() : "";
                loadFeedsTab();
            };

            document.getElementById('btn-search-discover-feeds')?.addEventListener('click', triggerSearch);
            document.getElementById('discover-feed-search-input')?.addEventListener('keydown', (e) => {
                if (e.key === 'Enter') {
                    e.preventDefault();
                    triggerSearch();
                }
            });

            const feedsListContainer = document.getElementById('discover-feeds-list') as HTMLDivElement;
            if (res && res.feeds && res.feeds.length > 0) {
                res.feeds.forEach((feed: any) => {
                    const savedItem = (state.savedFeeds || []).find((f: SavedFeedItem) => f.uri === feed.uri);
                    const isSaved = !!savedItem;
                    const isPinned = savedItem ? savedItem.pinned : false;

                    const statusBadge = isPinned ? i18n.t('feeds.pinnedBadge') : (isSaved ? i18n.t('feeds.savedBadge') : '');

                    const div = document.createElement('article');
                    div.classList.add('post-item');
                    div.setAttribute('role', 'article');
                    div.setAttribute('tabindex', '0');
                    div.dataset.index = state.currentPosts.length.toString();
                    div.dataset.uri = feed.uri;

                    let actionButtonsHtml = `<button class="btn-open-feed" data-uri="${feed.uri}">${i18n.t('feeds.openFeed')}</button><button class="btn-feed-details" data-uri="${esc(feed.uri)}">${esc(i18n.t('v24.feedDetailsBtn'))}</button>`;
                    if (!isSaved) {
                        actionButtonsHtml += `
                            <button class="btn-save-feed" data-uri="${feed.uri}">${i18n.t('feeds.saveFeed')}</button>
                            <button class="btn-pin-feed" data-uri="${feed.uri}">${i18n.t('feeds.pin')}</button>
                        `;
                    } else {
                        const pinLabel = isPinned ? i18n.t('feeds.unpin') : i18n.t('feeds.pin');
                        actionButtonsHtml += `
                            <button class="btn-pin-feed" data-uri="${esc(feed.uri)}">${esc(pinLabel)}</button>
                            <button class="btn-remove-feed" data-uri="${feed.uri}" style="background:#d32f2f; color:#fff; border:none; border-radius:4px; padding:4px 8px;">${i18n.t('feeds.remove')}</button>
                        `;
                    }
                    actionButtonsHtml += `<button class="btn-like-feed">${esc(feed.viewerLike ? i18n.t('sec2.unlikeFeedBtn') : i18n.t('sec2.likeFeedBtn'))}</button>`;

                    div.innerHTML = `
                        <h3>${esc(feed.displayName)}${statusBadge}</h3>
                        <p>${linkify(feed.description || i18n.t('feeds.noDescription'))}</p>
                        <small>${i18n.t('feeds.createdBy', { creator: renderProfileLink(feed.creator) })}</small>
                        <div style="font-size: 0.8em; margin-top: 5px;">${i18n.t('feeds.likes', { count: (feed.likesCount || feed.likeCount || 0).toString() })}</div>
                        <div class="actions" style="margin-top: 10px; display:flex; gap:10px; flex-wrap:wrap;">
                            ${actionButtonsHtml}
                        </div>
                    `;

                    div.querySelector('.btn-open-feed')?.addEventListener('click', (e) => {
                        e.stopPropagation();
                        state.currentFeedUri = feed.uri;
                        switchTab('timeline');
                        announcePolite(i18n.t('feeds.feedLoaded', { displayName: feed.displayName }));
                    });
                    div.querySelector('.btn-feed-details')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        try {
                            const info = await window.go.services.FeedService.GetFeedGenerator(feed.uri);
                            if (info) {
                                const msg = i18n.t('v24.feedDetailsSummary', {
                                    name: info.displayName || feed.displayName,
                                    creator: info.creator || feed.creator || '',
                                    likes: String(info.likeCount || 0),
                                    online: info.isOnline ? i18n.t('v24.yes') : i18n.t('v24.no'),
                                    interactions: info.acceptsInteractions ? i18n.t('v24.yes') : i18n.t('v24.no'),
                                    desc: info.description || i18n.t('feeds.noDescription'),
                                });
                                await promptDialog(msg, info.uri || feed.uri, i18n.t('v24.feedDetailsBtn'));
                            }
                        } catch (err: unknown) {
                            announceAssertive(String(err));
                        }
                    });

                    div.querySelector('.btn-like-feed')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        const btn = e.currentTarget as HTMLButtonElement;
                        try {
                            if (feed.viewerLike) {
                                await window.go.services.FeedService.UnlikeFeedGenerator(feed.viewerLike);
                                feed.viewerLike = "";
                                btn.textContent = i18n.t('sec2.likeFeedBtn');
                                announceAssertive(i18n.t('sec2.feedUnlikedSuccess'));
                            } else {
                                const likeUri = await window.go.services.FeedService.LikeFeedGenerator(feed.uri, feed.cid || "");
                                feed.viewerLike = likeUri;
                                btn.textContent = i18n.t('sec2.unlikeFeedBtn');
                                announceAssertive(i18n.t('sec2.feedLikedSuccess'));
                            }
                        } catch (err: unknown) {
                            announceAssertive(i18n.t('post.error', { error: String(err) }));
                        }
                    });

                    div.querySelector('.btn-save-feed')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        try {
                            const existingUris = (state.savedFeeds || []).map((f: SavedFeedItem) => f.uri);
                            const pinnedUris = (state.savedFeeds || []).filter((f: SavedFeedItem) => f.pinned).map((f: SavedFeedItem) => f.uri);
                            if (!existingUris.includes(feed.uri)) {
                                existingUris.push(feed.uri);
                            }
                            await window.go.services.SocialService.UpdateSavedFeeds(pinnedUris, existingUris);
                            announceAssertive(i18n.t('feeds.feedSaved', { displayName: feed.displayName }));
                            loadFeedsTab();
                        } catch (err) {
                            announceAssertive(i18n.t('feeds.feedSaveError'));
                        }
                    });

                    div.querySelector('.btn-pin-feed')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        try {
                            const existingUris = (state.savedFeeds || []).map((f: SavedFeedItem) => f.uri);
                            if (!existingUris.includes(feed.uri)) {
                                existingUris.push(feed.uri);
                            }
                            const currentPinned = (state.savedFeeds || []).filter((f: SavedFeedItem) => f.pinned && f.uri !== feed.uri).map((f: SavedFeedItem) => f.uri);
                            const newPinned = isPinned ? currentPinned : [...currentPinned, feed.uri];
                            await window.go.services.SocialService.UpdateSavedFeeds(newPinned, existingUris);
                            announceAssertive(isPinned ? i18n.t('feeds.feedUnpinned', { displayName: feed.displayName }) : i18n.t('feeds.feedPinned', { displayName: feed.displayName }));
                            loadFeedsTab();
                        } catch (err) {
                            announceAssertive(i18n.t('feeds.feedUpdateError'));
                        }
                    });

                    div.querySelector('.btn-remove-feed')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        if (await confirmDialog(i18n.t('feeds.confirmRemove', { displayName: feed.displayName }), i18n.t('feeds.removeFeedTitle'))) {
                            try {
                                const newSaved = (state.savedFeeds || []).filter((f: SavedFeedItem) => f.uri !== feed.uri).map((f: SavedFeedItem) => f.uri);
                                const newPinned = (state.savedFeeds || []).filter((f: SavedFeedItem) => f.pinned && f.uri !== feed.uri).map((f: SavedFeedItem) => f.uri);
                                await window.go.services.SocialService.UpdateSavedFeeds(newPinned, newSaved);
                                announceAssertive(i18n.t('feeds.feedRemoved'));
                                loadFeedsTab();
                            } catch (err) {
                                announceAssertive(i18n.t('feeds.feedUpdateError'));
                            }
                        }
                    });

                    div.addEventListener('click', () => {
                        state.currentFeedUri = feed.uri;
                        switchTab('timeline');
                        announcePolite(i18n.t('feeds.feedLoaded', { displayName: feed.displayName }));
                    });
                    div.addEventListener('keydown', (e) => {
                        if (e.key === 'Enter') {
                            e.preventDefault();
                            state.currentFeedUri = feed.uri;
                            switchTab('timeline');
                        }
                    });
                    div.addEventListener('focus', () => {
                        const idx = parseInt(div.dataset.index || "-1");
                        if (!isNaN(idx) && idx >= 0) {
                            state.focusedPostIndex = idx;
                        }
                    });
                    (feedsListContainer || container).appendChild(div);
                    state.currentPosts.push(div);
                });
                announcePolite(i18n.t('feeds.popularFeedsLoaded', { count: res.feeds.length.toString() }));
            } else {
                if (feedsListContainer) feedsListContainer.innerHTML = `<p>${i18n.t('feeds.noPopularFeedFound')}</p>`;
                else container.innerHTML = `<p>${i18n.t('feeds.noPopularFeedFound')}</p>`;
            }
        } else if (state.feedsTabMode === 'suggestedFeeds') {
            const res = await window.go.services.FeedService.GetSuggestedFeeds("");
            container.innerHTML = '';
            if (res && res.feeds && res.feeds.length > 0) {
                res.feeds.forEach((feed) => {
                    const savedItem = (state.savedFeeds || []).find((f: SavedFeedItem) => f.uri === feed.uri);
                    const isSaved = !!savedItem;
                    const div = document.createElement('article');
                    div.classList.add('post-item');
                    div.setAttribute('role', 'article');
                    div.setAttribute('tabindex', '0');
                    div.dataset.index = state.currentPosts.length.toString();
                    div.dataset.uri = feed.uri;
                    div.innerHTML = `
                        <h3>${esc(feed.displayName)}</h3>
                        <p>${linkify(feed.description || i18n.t('feeds.noDescription'))}</p>
                        <small>${i18n.t('feeds.createdBy', { creator: renderProfileLink(feed.creator) })}</small>
                        <div style="font-size: 0.8em; margin-top: 5px;">${i18n.t('feeds.likes', { count: (feed.likeCount || 0).toString() })}</div>
                        <div class="actions" style="margin-top: 10px; display:flex; gap:10px; flex-wrap:wrap;">
                            <button class="btn-open-feed">${esc(i18n.t('feeds.openFeed'))}</button>
                            ${!isSaved ? `<button class="btn-save-feed">${esc(i18n.t('feeds.saveFeed'))}</button>` : ''}
                            <button class="btn-like-feed">${esc(feed.viewerLike ? i18n.t('sec2.unlikeFeedBtn') : i18n.t('sec2.likeFeedBtn'))}</button>
                        </div>
                    `;
                    div.querySelector('.btn-open-feed')?.addEventListener('click', (e) => {
                        e.stopPropagation();
                        state.currentFeedUri = feed.uri;
                        switchTab('timeline');
                        announcePolite(i18n.t('feeds.feedLoaded', { displayName: feed.displayName }));
                    });
                    div.querySelector('.btn-feed-details')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        try {
                            const info = await window.go.services.FeedService.GetFeedGenerator(feed.uri);
                            if (info) {
                                const msg = i18n.t('v24.feedDetailsSummary', {
                                    name: info.displayName || feed.displayName,
                                    creator: info.creator || feed.creator || '',
                                    likes: String(info.likeCount || 0),
                                    online: info.isOnline ? i18n.t('v24.yes') : i18n.t('v24.no'),
                                    interactions: info.acceptsInteractions ? i18n.t('v24.yes') : i18n.t('v24.no'),
                                    desc: info.description || i18n.t('feeds.noDescription'),
                                });
                                await promptDialog(msg, info.uri || feed.uri, i18n.t('v24.feedDetailsBtn'));
                            }
                        } catch (err: unknown) {
                            announceAssertive(String(err));
                        }
                    });
                    div.querySelector('.btn-save-feed')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        try {
                            const existingUris = (state.savedFeeds || []).map((f: SavedFeedItem) => f.uri);
                            const pinnedUris = (state.savedFeeds || []).filter((f: SavedFeedItem) => f.pinned).map((f: SavedFeedItem) => f.uri);
                            if (!existingUris.includes(feed.uri)) existingUris.push(feed.uri);
                            await window.go.services.SocialService.UpdateSavedFeeds(pinnedUris, existingUris);
                            announceAssertive(i18n.t('feeds.feedSaved', { displayName: feed.displayName }));
                            loadFeedsTab();
                        } catch (_) {
                            announceAssertive(i18n.t('feeds.feedSaveError'));
                        }
                    });
                    div.querySelector('.btn-like-feed')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        const btn = e.currentTarget as HTMLButtonElement;
                        try {
                            if (feed.viewerLike) {
                                await window.go.services.FeedService.UnlikeFeedGenerator(feed.viewerLike);
                                feed.viewerLike = "";
                                btn.textContent = i18n.t('sec2.likeFeedBtn');
                                announceAssertive(i18n.t('sec2.feedUnlikedSuccess'));
                            } else {
                                const likeUri = await window.go.services.FeedService.LikeFeedGenerator(feed.uri, feed.cid || "");
                                feed.viewerLike = likeUri;
                                btn.textContent = i18n.t('sec2.unlikeFeedBtn');
                                announceAssertive(i18n.t('sec2.feedLikedSuccess'));
                            }
                        } catch (err: unknown) {
                            announceAssertive(i18n.t('post.error', { error: String(err) }));
                        }
                    });
                    div.addEventListener('focus', () => {
                        const idx = parseInt(div.dataset.index || "-1", 10);
                        if (!isNaN(idx) && idx >= 0) state.focusedPostIndex = idx;
                    });
                    container.appendChild(div);
                    state.currentPosts.push(div);
                });
            } else {
                container.innerHTML = `<p>${i18n.t('feeds.noPopularFeedFound')}</p>`;
            }
        } else if (state.feedsTabMode === 'trending') {
            const [res, topicsRes] = await Promise.all([
                window.go.services.FeedService.GetTrends(25).catch(() => null),
                window.go.services.FeedService.GetTrendingTopics ? window.go.services.FeedService.GetTrendingTopics(14).catch(() => null) : Promise.resolve(null),
            ]);
            container.innerHTML = '';

            if (res && res.trends && res.trends.length > 0) {
                res.trends.forEach((trend: TrendDTO) => {
                    const name = trend.displayName || trend.topic;
                    const startedAt = trend.startedAt ? formatPostDate(trend.startedAt) : "";

                    const details: string[] = [i18n.t('feeds.trendPosts', { count: (trend.postCount || 0).toString() })];
                    if (trend.category && trend.category !== 'other') details.push(trend.category);
                    if (startedAt) details.push(i18n.t('feeds.trendStartedAt', { date: startedAt }));

                    const div = document.createElement('article');
                    div.classList.add('post-item');
                    div.setAttribute('role', 'article');
                    div.setAttribute('tabindex', '0');
                    div.dataset.index = state.currentPosts.length.toString();
                    div.dataset.text = i18n.t('feeds.trendAria', {
                        name,
                        description: trend.description || i18n.t('feeds.trendNoDescription'),
                        details: details.join(', ')
                    });

                    const hotBadge = trend.status === 'hot' ? ` <small>${i18n.t('feeds.trendHot')}</small>` : '';
                    div.innerHTML = `
                        <h3>${esc(name)}${hotBadge}</h3>
                        ${trend.description ? `<p>${esc(trend.description)}</p>` : ''}
                        <div style="font-size: 0.85em; margin-top: 5px;">${esc(details.join(' · '))}</div>
                    `;

                    const openTrend = () => openTrendLink(trend.link, name);
                    div.addEventListener('click', openTrend);
                    div.addEventListener('keydown', (e) => {
                        if (e.key === 'Enter') {
                            e.preventDefault();
                            openTrend();
                        }
                    });
                    div.addEventListener('focus', () => {
                        const idx = parseInt(div.dataset.index || "-1");
                        if (!isNaN(idx) && idx >= 0) {
                            state.focusedPostIndex = idx;
                        }
                    });

                    container.appendChild(div);
                    state.currentPosts.push(div);
                });
            }

            const extraTopics = [...(topicsRes?.topics || []), ...(topicsRes?.suggested || [])];
            if (extraTopics.length > 0) {
                const heading = document.createElement('h3');
                heading.textContent = i18n.t('v24.trendingTopicsHeading');
                heading.style.marginTop = '16px';
                container.appendChild(heading);
                extraTopics.forEach((topic) => {
                    const name = topic.displayName || topic.topic;
                    const div = document.createElement('article');
                    div.classList.add('post-item');
                    div.setAttribute('role', 'article');
                    div.setAttribute('tabindex', '0');
                    div.dataset.index = state.currentPosts.length.toString();
                    div.innerHTML = `<h4>${esc(name)}</h4>${topic.description ? `<p>${esc(topic.description)}</p>` : ''}`;
                    const openTopic = () => openTrendLink(topic.link, name);
                    div.addEventListener('click', openTopic);
                    div.addEventListener('keydown', (e) => {
                        if (e.key === 'Enter') {
                            e.preventDefault();
                            openTopic();
                        }
                    });
                    div.addEventListener('focus', () => {
                        const idx = parseInt(div.dataset.index || "-1");
                        if (!isNaN(idx) && idx >= 0) state.focusedPostIndex = idx;
                    });
                    container.appendChild(div);
                    state.currentPosts.push(div);
                });
            }

            if (state.currentPosts.length > 0) {
                announcePolite(i18n.t('feeds.trendsLoaded', { count: state.currentPosts.length.toString() }));
            } else {
                container.innerHTML = `<p>${i18n.t('feeds.noTrendsFound')}</p>`;
                announcePolite(i18n.t('feeds.noTrendsFound'));
            }
        } else if (state.feedsTabMode === 'suggested') {
            const [actorRes, fallbackRes, spRes] = await Promise.all([
                window.go.services.SocialService.GetActorSuggestions ? window.go.services.SocialService.GetActorSuggestions("").catch(() => null) : Promise.resolve(null),
                window.go.services.SocialService.GetSuggestedFollows().catch(() => null),
                window.go.services.SocialService.GetSuggestedStarterPacks ? window.go.services.SocialService.GetSuggestedStarterPacks(8).catch(() => null) : Promise.resolve(null),
            ]);
            const res = (actorRes && actorRes.profiles && actorRes.profiles.length > 0) ? actorRes : fallbackRes;
            container.innerHTML = '';

            if (spRes && spRes.starterPacks && spRes.starterPacks.length > 0) {
                const spHeader = document.createElement('h3');
                spHeader.textContent = i18n.t('v24.suggestedStarterPacksTitle');
                container.appendChild(spHeader);
                spRes.starterPacks.forEach((sp) => {
                    const card = document.createElement('article');
                    card.classList.add('post-item');
                    card.setAttribute('role', 'article');
                    card.setAttribute('tabindex', '0');
                    card.dataset.index = state.currentPosts.length.toString();
                    card.innerHTML = `
                        <h4>${esc(sp.name)}</h4>
                        ${sp.description ? `<p>${linkify(sp.description)}</p>` : ''}
                        <small>${esc(i18n.t('feeds.createdBy', { creator: sp.creator || '' }))}</small>
                    `;
                    card.addEventListener('focus', () => {
                        const idx = parseInt(card.dataset.index || "-1", 10);
                        if (!isNaN(idx) && idx >= 0) state.focusedPostIndex = idx;
                    });
                    container.appendChild(card);
                    state.currentPosts.push(card);
                });
            }

            if (res && res.profiles && res.profiles.length > 0) {
                res.profiles.forEach((prof: ProfileDTO) => {
                    const div = document.createElement('article');
                    div.classList.add('post-item');
                    div.setAttribute('role', 'article');
                    div.setAttribute('tabindex', '0');
                    div.dataset.index = state.currentPosts.length.toString();
                    const profNameAria = prof.pronouns
                        ? `${prof.displayName || prof.handle}. ${i18n.t('profile.pronounsLabel')}: ${prof.pronouns}`
                        : (prof.displayName || prof.handle);
                    const profPronounsHtml = prof.pronouns
                        ? `<p class="profile-pronouns" style="margin: 2px 0; font-size: 0.9em; color: var(--text-muted, #9ca3af);">${esc(prof.pronouns)}</p>`
                        : '';
                    div.dataset.text = i18n.t('profile.profileCardAria', {
                        name: profNameAria,
                        desc: prof.description || ''
                    });
                    div.setAttribute('aria-label', div.dataset.text);

                    const followBtnLabel = prof.viewerFollowing ? i18n.t('profile.unfollowBtn') : i18n.t('profile.followBtn');
                    div.innerHTML = `
                        <h3>${esc(prof.displayName || prof.handle)} <small>(${renderProfileLink(prof.handle)})</small></h3>
                        ${profPronounsHtml}
                        ${prof.description ? `<p>${linkify(prof.description)}</p>` : ''}
                        <div class="actions" style="margin-top:8px; display:flex; gap:8px;">
                            <button type="button" class="btn-open-suggested-profile">${i18n.t('lists.viewProfile')}</button>
                            <button type="button" class="btn-follow-suggested" data-did="${esc(prof.did)}" data-following="${esc(prof.viewerFollowing || '')}">${followBtnLabel}</button>
                        </div>
                    `;

                    const openSuggestedProfile = () => {
                        state.currentHandle = prof.handle;
                        state.profileTabMode = 'posts';
                        announcePolite(i18n.t('profile.openingProfile', { handle: state.currentHandle }));
                        switchTab('profile');
                    };

                    div.querySelector('.btn-open-suggested-profile')?.addEventListener('click', (e) => {
                        e.stopPropagation();
                        openSuggestedProfile();
                    });

                    div.querySelector('.btn-follow-suggested')?.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        const btn = e.currentTarget as HTMLButtonElement;
                        const followingUri = btn.dataset.following || "";
                        try {
                            if (followingUri) {
                                announcePolite(i18n.t('profile.unfollowingAction'));
                                await window.go.services.SocialService.Unfollow(followingUri);
                                btn.dataset.following = "";
                                btn.textContent = i18n.t('profile.followBtn');
                                announceAssertive(i18n.t('profile.unfollowedSuccess'));
                            } else {
                                announcePolite(i18n.t('profile.followingAction'));
                                await window.go.services.SocialService.Follow(prof.did);
                                btn.textContent = i18n.t('profile.unfollowBtn');
                                announceAssertive(i18n.t('profile.followedSuccess'));
                                loadFeedsTab();
                            }
                        } catch (err: unknown) {
                            announceAssertive(String(err));
                        }
                    });

                    div.addEventListener('click', (e) => {
                        if (!(e.target as HTMLElement).closest('button')) {
                            openSuggestedProfile();
                        }
                    });
                    div.addEventListener('keydown', (e) => {
                        if (e.key === 'Enter' && !(e.target as HTMLElement).closest('button')) {
                            e.preventDefault();
                            openSuggestedProfile();
                        }
                    });
                    div.addEventListener('focus', () => {
                        const idx = parseInt(div.dataset.index || "-1", 10);
                        if (!isNaN(idx) && idx >= 0) {
                            state.focusedPostIndex = idx;
                        }
                    });

                    container.appendChild(div);
                    state.currentPosts.push(div);
                });
                announcePolite(i18n.t('feeds.suggestedLoaded', { count: res.profiles.length.toString() }));
            } else {
                container.innerHTML = `<p>${i18n.t('feeds.noSuggestedFound')}</p>`;
                announcePolite(i18n.t('feeds.noSuggestedFound'));
            }
        }
    } catch (err) {
        console.error(err);
        container.innerHTML = `<p>${i18n.t('feeds.loadFeedsError')}</p>`;
        announceAssertive(i18n.t('feeds.loadFeedsError'));
    } finally {
        container.setAttribute('aria-busy', 'false');
        state.tabStates['feeds'].loaded = true;
        if (state.currentPosts.length > 0) {
            state.focusedPostIndex = 0;
            if (isWindowActive() && !document.querySelector('dialog[open]')) {
                state.currentPosts[0].focus();
            }
        } else {
            state.focusedPostIndex = -1;
        }
    }
}
