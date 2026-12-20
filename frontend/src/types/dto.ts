/**
 * TypeScript mirrors of the DTOs the Go services return (see services/models.go).
 *
 * These replace `any` at the boundary between the Wails bindings and the UI, so
 * a renamed or removed field is a compile error instead of `undefined` on
 * screen.
 */

export interface ImageDTO {
    thumb: string;
    fullsize: string;
    alt: string;
    width?: number;
    height?: number;
}

export interface ExternalEmbedDTO {
    uri: string;
    title: string;
    description: string;
    thumb: string;
    sourceTitle?: string;
    sourceUri?: string;
}

export interface VideoCaptionDTO {
    lang: string;
    url: string;
}

export interface VideoEmbedDTO {
    playlist: string;
    thumbnail: string;
    alt: string;
    presentation: string;
    captions?: VideoCaptionDTO[];
}

export interface VideoUploadLimitsDTO {
    canUpload: boolean;
    remainingDailyVideos: number;
    remainingDailyBytes: number;
    message?: string;
    error?: string;
}

export interface PostDTO {
    uri: string;
    cid: string;
    authorName: string;
    authorHandle: string;
    authorDid: string;
    authorPronouns?: string;
    authorVerified?: boolean;
    authorIsBot?: boolean;
    text: string;
    createdAt: string;
    editedAt?: string;
    langs?: string[];
    replyCount: number;
    repostCount: number;
    likeCount: number;
    quoteCount?: number;
    bookmarkCount?: number;
    knownLikers?: string[];
    opThreadPostCount?: number;
    opThreadPostIndex?: number;
    isReply: boolean;
    replyToAuthor: string;
    replyToAuthorName?: string;
    replyToUri: string;
    rootAuthor: string;
    rootAuthorName?: string;
    rootUri: string;
    parentPost: PostDTO | null;
    rootPost: PostDTO | null;
    repostedBy: string;
    repostedByHandle: string;
    quotePost: PostDTO | null;
    quoteDetached?: boolean;
    quoteDetachedUri?: string;
    imageAlts: string[] | null;
    images: ImageDTO[] | null;
    external: ExternalEmbedDTO | null;
    video: VideoEmbedDTO | null;
    hasMedia: boolean;
    labels?: string[];
    viewerLike: string;
    viewerRepost: string;
    viewerBookmark: string;
    viewerThreadMuted?: boolean;
    embeddingDisabled?: boolean;
    replyDisabled?: boolean;
    feedContext?: string;
    isPinned?: boolean;

    /** Present only on notification-derived posts. */
    indexedAt?: string;
    isRepostOfRepost?: boolean;
}

/**
 * What the post renderer actually accepts.
 *
 * Feeds deliver a full PostDTO, but the notifications view synthesises posts
 * from notification records and can only fill in some fields. The renderer
 * guards every optional field, so this models the real contract.
 */
/** A post that was just created, plus the root of the thread it belongs to. */
export interface PostRefDTO {
  uri: string;
  cid: string;
  rootUri: string;
  rootCid: string;
  /** Error code for something that failed after the post was published. */
  warning?: string;
}

export type PostView = Partial<PostDTO> & Pick<PostDTO, 'uri' | 'cid' | 'authorHandle'>;

export interface FeedDTO {
    cursor: string;
    posts: PostDTO[] | null;
    debugMessage?: string;
    hasOtherReplies?: boolean;
}

export interface LabelerPolicyDTO {
    identifier: string;
    severity: string;
    blurs: string;
    defaultSetting: string;
    adultOnly: boolean;
    title: string;
    description: string;
}

export interface LabelerDTO {
    did: string;
    handle: string;
    displayName: string;
    description: string;
    avatar: string;
    banner: string;
    likeCount: number;
    isSubscribed: boolean;
    viewerLike: string;
    indexedAt: string;
    policies: LabelerPolicyDTO[] | null;
}

export interface ActivitySubscriptionDTO {
    post: boolean;
    reply: boolean;
}

export interface ActorStatusDTO {
    status: string;
    uri?: string;
    title?: string;
    description?: string;
    expiresAt?: string;
    isActive: boolean;
}

export interface ProfileLinkDTO {
    uri?: string;
    cid?: string;
    title: string;
    url: string;
}

export interface ProfileDTO {
    did: string;
    handle: string;
    displayName: string;
    description: string;
    pronouns?: string;
    avatar: string;
    createdAt?: string;
    website?: string;
    links?: ProfileLinkDTO[];
    followersCount: number;
    followsCount: number;
    postsCount: number;
    viewerFollowing: string;
    viewerFollowedBy: string;
    viewerMuted: boolean;
    viewerBlocking: string;
    viewerBlockedBy: boolean;
    pinnedPostUri: string;
    isMe: boolean;
    isLabeler: boolean;
    viewerSubscribedLabeler: boolean;
    viewerActivitySubscription?: ActivitySubscriptionDTO | null;
    labelerInfo?: LabelerDTO;
    listItemUri?: string;
    verified?: boolean;
    trustedVerifier?: boolean;
    isBot?: boolean;
    hideFromLoggedOut?: boolean;
    hideFromAlgorithmicRecommendations?: boolean;
    verifiedBy?: string[];
    allowActivitySubscriptions?: string;
    germMessageMeUrl?: string;
    germShowButtonTo?: string;
    status?: ActorStatusDTO | null;
}

export interface GermDeclarationDTO {
    exists: boolean;
    version?: string;
    showButtonTo: string;
    messageMeUrl: string;
}

export interface ProfileListDTO {
    cursor: string;
    profiles: ProfileDTO[] | null;
}

export interface FeedGeneratorDTO {
    uri: string;
    cid: string;
    did: string;
    creator: string;
    displayName: string;
    description: string;
    likeCount: number;
    avatar: string;
    viewerLike?: string;
    acceptsInteractions?: boolean;
    isOnline?: boolean;
    isValid?: boolean;
}

export interface FeedGeneratorResponseDTO {
    cursor: string;
    feeds: FeedGeneratorDTO[] | null;
}

export interface StarterPackDTO {
    uri: string;
    cid: string;
    name: string;
    description: string;
    creator: string;
    creatorDid?: string;
    listUri: string;
    joinedWeekCount?: number;
    joinedAllTimeCount?: number;
    feeds?: FeedGeneratorDTO[];
    members?: ProfileDTO[];
    listItemUri?: string;
}

export interface StarterPackResponseDTO {
    cursor: string;
    starterPacks: StarterPackDTO[] | null;
}

export interface NotificationDTO {
    uri: string;
    cid: string;
    authorDid: string;
    authorName: string;
    authorHandle: string;
    reason: string;
    indexedAt: string;
    text: string;
    reasonSubject: string;
    hasMedia: boolean;
    video: VideoEmbedDTO | null;
    quoteAuthorName?: string;
    quoteAuthorHandle?: string;
    quoteText?: string;
    quoteUri?: string;
    hydratedPost?: PostDTO;
    replyParentUri?: string;
    replyParentAuthorDid?: string;
    replyParentAuthorHandle?: string;
    replyParentAuthorName?: string;
}

export interface NotificationListDTO {
    cursor: string;
    notifications: NotificationDTO[] | null;
}

export interface NotificationFilterablePrefDTO {
    include: string;
    list: boolean;
    push: boolean;
}

export interface NotificationChatPrefDTO {
    include: string;
    push: boolean;
}

export interface NotificationSimplePrefDTO {
    list: boolean;
    push: boolean;
}

export interface NotificationPreferencesDTO {
    priority: boolean;
    chat: NotificationChatPrefDTO;
    follow: NotificationFilterablePrefDTO;
    like: NotificationFilterablePrefDTO;
    likeViaRepost: NotificationFilterablePrefDTO;
    mention: NotificationFilterablePrefDTO;
    quote: NotificationFilterablePrefDTO;
    reply: NotificationFilterablePrefDTO;
    repost: NotificationFilterablePrefDTO;
    repostViaRepost: NotificationFilterablePrefDTO;
    starterpackJoined: NotificationSimplePrefDTO;
    subscribedPost: NotificationSimplePrefDTO;
    unverified: NotificationSimplePrefDTO;
    verified: NotificationSimplePrefDTO;
}

export interface SavedFeedDTO {
    uri: string;
    cid: string;
    displayName: string;
    creator: string;
    pinned: boolean;
}

export interface TrendDTO {
    topic: string;
    displayName: string;
    description: string;
    link: string;
    category: string;
    status: string;
    postCount: number;
    startedAt: string;
    actors: string[] | null;
}

export interface TrendListDTO {
    trends: TrendDTO[] | null;
}

export interface MuteScopeDTO {
    muted: boolean;
    mutedOnlyReposts: boolean;
    mutedOnlyQuoteposts: boolean;
}

export interface UpdateInfoDTO {
    hasUpdate: boolean;
    currentVersion: string;
    latestVersion: string;
    releaseUrl?: string;
    releaseURL?: string;
}

export interface ChatMemberDTO {
    did: string;
    handle: string;
    displayName: string;
    avatar?: string;
}

export interface ChatReactionDTO {
    value: string;
    senderDid: string;
    isMine: boolean;
}

export interface ChatMessageDTO {
    id: string;
    rev: string;
    sender: string;
    senderDid: string;
    senderHandle?: string;
    senderDisplayName?: string;
    text: string;
    sentAt: string;
    embedUri?: string;
    replyToMessageId?: string;
    replyToMessageText?: string;
    replyToSender?: string;
    replyToSenderDid?: string;
    replyToSenderHandle?: string;
    replyToSenderDisplayName?: string;
    replyToDeleted?: boolean;
    replyToBeforeJoin?: boolean;
    reactions?: ChatReactionDTO[];
    joinLinkCode?: string;
    joinLinkGroupName?: string;
}

export interface ChatMemberListDTO {
    cursor: string;
    members: ChatMemberDTO[] | null;
}

export interface ChatConvoDTO {
    id: string;
    rev: string;
    members: ChatMemberDTO[];
    lastMessage: string;
    unreadCount: number;
    muted?: boolean;
    cursor?: string;
    isGroup?: boolean;
    groupName?: string;
    lockStatus?: string;
    joinLinkCode?: string;
    joinLinkEnabled?: boolean;
    joinLinkRequireApproval?: boolean;
    joinRequestCount?: number;
    unreadJoinRequestCount?: number;
    memberCount?: number;
    memberLimit?: number;
}

export interface ChatMessagesDTO {
    cursor: string;
    messages: ChatMessageDTO[] | null;
}

export interface ChatGroupJoinLinkDTO {
    code: string;
    createdAt: string;
    enabledStatus: string;
    joinRule: string;
    requireApproval: boolean;
}

export interface ChatJoinRequestDTO {
    convoId: string;
    requestedAt: string;
    requestedBy: ChatMemberDTO;
}

export interface ChatJoinRequestListDTO {
    cursor: string;
    requests: ChatJoinRequestDTO[] | null;
}

export interface ChatAvailabilityDTO {
    canChat: boolean;
    convoId?: string;
    convo?: ChatConvoDTO;
}

export interface SavedAccountDTO {
    did: string;
    handle: string;
    isActive: boolean;
    authType?: string;
}

export interface AppPasswordDTO {
    name: string;
    password?: string;
    createdAt: string;
    privileged: boolean;
}

export interface AccountStatusDTO {
    activated: boolean;
    validDid: boolean;
    repoCommit: string;
    repoRev: string;
    repoBlocks: number;
    indexedRecords: number;
    privateStateValues: number;
    expectedBlobs: number;
    importedBlobs: number;
}

export interface DraftImageEmbedDTO {
    localPath: string;
    alt?: string;
}

export interface DraftVideoCaptionDTO {
    lang: string;
    content: string;
}

export interface DraftVideoEmbedDTO {
    localPath: string;
    alt?: string;
    captions?: DraftVideoCaptionDTO[];
}

export interface DraftExternalEmbedDTO {
    uri: string;
}

export interface DraftRecordEmbedDTO {
    uri: string;
    cid: string;
}

export interface DraftDTO {
    id: string;
    text: string;
    posts?: string[];
    langs?: string[];
    selfLabels?: string[];
    threadgateAllow?: string[];
    disableQuotes?: boolean;
    deviceId?: string;
    deviceName?: string;
    images?: DraftImageEmbedDTO[];
    gallery?: DraftImageEmbedDTO[];
    videos?: DraftVideoEmbedDTO[];
    externals?: DraftExternalEmbedDTO[];
    records?: DraftRecordEmbedDTO[];
    createdAt: string;
    updatedAt: string;
}

export interface DraftInputDTO {
    id?: string;
    posts: string[];
    langs?: string[];
    selfLabels?: string[];
    threadgateAllow?: string[];
    disableQuotes?: boolean;
    deviceId?: string;
    deviceName?: string;
    images?: DraftImageEmbedDTO[];
    videos?: DraftVideoEmbedDTO[];
    externals?: DraftExternalEmbedDTO[];
    records?: DraftRecordEmbedDTO[];
}

export interface VideoCaptionInputDTO {
    path: string;
    lang: string;
}

export interface VideoUploadStatusDTO {
    jobId: string;
    state: string;
    partCount: number;
    partSizeBytes: number;
    receivedParts?: number[];
    expiresAt?: string;
    failureReason?: string;
    completedJobId?: string;
}

export interface CreatePostInputDTO {
    text: string;
    replyToUri?: string;
    replyToCid?: string;
    rootUri?: string;
    rootCid?: string;
    quoteUri?: string;
    quoteCid?: string;
    imagePaths?: string[];
    altTexts?: string[];
    videoPath?: string;
    videoAlt?: string;
    videoPresentation?: string;
    videoWidth?: number;
    videoHeight?: number;
    captions?: VideoCaptionInputDTO[];
    linkUrl?: string;
    language?: string;
    threadgate?: string;
    disableQuotes?: boolean;
    gifUrl?: string;
    listUris?: string[];
    selfLabels?: string[];
}

export interface DraftListDTO {
    cursor: string;
    drafts: DraftDTO[] | null;
}

export interface ListDTO {
    uri: string;
    cid: string;
    name: string;
    purpose: string;
    description: string;
    creator: string;
    creatorDid?: string;
    creatorHandle?: string;
    avatar?: string;
    listItemCount?: number;
    viewerMuted?: boolean;
    viewerBlock?: string;
    viewerSubscribed?: boolean;
    referenceListOptOutUri?: string;
}

export interface ListResponseDTO {
    cursor: string;
    lists: ListDTO[] | null;
}

export interface ListWithMembershipDTO {
    list: ListDTO;
    listItemUri?: string;
    isMember: boolean;
}

export interface ListMembershipResponseDTO {
    cursor: string;
    items: ListWithMembershipDTO[] | null;
}

export interface StarterPackWithMembershipDTO {
    starterPack: StarterPackDTO;
    listItemUri?: string;
    isMember: boolean;
}

export interface StarterPackMembershipResponseDTO {
    cursor: string;
    items: StarterPackWithMembershipDTO[] | null;
}

export interface RelationshipDTO {
    did: string;
    following?: string;
    followedBy?: string;
    blocking?: string;
    blockedBy?: string;
}

export interface AgeAssuranceStateDTO {
    status: string;
    access: string;
    lastInitiatedAt?: string;
}

export interface MutedWordDTO {
    id?: string;
    value: string;
    targets: string[];
    actorTarget?: string;
    expiresAt?: string;
}

export interface ContentFilterDTO {
    labelerDid?: string;
    label: string;
    visibility: string;
}

export interface PreferencesDTO {
    adultContentEnabled: boolean;
    contentFilters?: ContentFilterDTO[];
    mutedWords?: MutedWordDTO[];
    savedFeeds?: string[];
    pinnedFeeds?: string[];
    threadSort?: string;
    threadPrioritizeFollowed?: boolean;
    hideReplies?: boolean;
    hideReposts?: boolean;
    hideQuotePosts?: boolean;
    hideRepliesByUnfollowed?: boolean;
    hiddenPosts?: string[];
    defaultDisableQuotes?: boolean;
    defaultThreadgateRules?: string[];
    interests?: string[];
    hideVerificationBadges?: boolean;
    birthDate?: string;
    declaredAgeOver13?: boolean;
    declaredAgeOver16?: boolean;
    declaredAgeOver18?: boolean;
    liveEventHideAllFeeds?: boolean;
    liveEventHiddenFeedIds?: string[];
}

export interface TrendingTopicDTO {
    topic: string;
    displayName: string;
    description: string;
    link: string;
}

export interface TrendingTopicsDTO {
    topics: TrendingTopicDTO[] | null;
    suggested: TrendingTopicDTO[] | null;
}

export interface TaggedSuggestionDTO {
    tag: string;
    subjectType: string;
    subject: string;
}

export interface ContactSyncStatusDTO {
    synced: boolean;
    syncedAt?: string;
    matchesCount: number;
}

export interface AgeAssuranceConfigRegionDTO {
    countryCode: string;
    regionCode?: string;
    minAccessAge: number;
    platforms?: string[];
}

export interface AgeAssuranceConfigDTO {
    regions: AgeAssuranceConfigRegionDTO[] | null;
}

export interface ChatDeclarationDTO {
    allowIncoming: string;
    allowGroupInvites: string;
}

export interface ChatStatusDTO {
    canCreateGroups: boolean;
    chatDisabled: boolean;
    groupMemberLimit: number;
}

export interface ChatNotificationPrefsDTO {
    chatInclude: string;
    chatPush: boolean;
    chatRequestInclude: string;
    chatRequestPush: boolean;
}

export interface ChatGroupPreviewDTO {
    code: string;
    convoId: string;
    name: string;
    memberCount: number;
    memberLimit: number;
    ownerHandle: string;
    ownerDisplayName: string;
    requireApproval: boolean;
    status: string;
}

export interface ModerationInboxItemDTO {
    subjectUri: string;
    subjectCid: string;
    subjectDid: string;
    enforcementState: string;
    labels: string[] | null;
    appealState: string;
    appealNote: string;
    updatedAt: string;
}

export interface ModerationInboxListDTO {
    items: ModerationInboxItemDTO[] | null;
    cursor: string;
}

export interface ServerDescriptionDTO {
    did: string;
    availableUserDomains: string[] | null;
    inviteCodeRequired: boolean;
    phoneVerificationRequired: boolean;
    privacyPolicyUrl?: string;
    termsOfServiceUrl?: string;
    contactEmail?: string;
    blobUploadLimit?: number;
}

export interface HandleAvailabilityDTO {
    handle: string;
    available: boolean;
    suggestions?: string[];
}

export interface CreateAccountInputDTO {
    pdsHost: string;
    handle: string;
    email: string;
    password: string;
    inviteCode?: string;
    verificationCode?: string;
    verificationPhone?: string;
    recoveryKey?: string;
    remember: boolean;
}

export interface IdentityInfoDTO {
    did: string;
    handle: string;
    pds?: string;
}

export interface PDSMigrationStatusDTO {
    accountStatus: AccountStatusDTO | null;
    missingBlobCount: number;
    missingBlobCids?: string[];
    totalBlobs: number;
}

export interface PDSMigrationInputDTO {
    targetPds: string;
    handle: string;
    email: string;
    password: string;
    inviteCode?: string;
    plcToken: string;
    deactivateSource: boolean;
}

export interface PDSMigrationResultDTO {
    targetPds: string;
    did: string;
    handle: string;
    importedRepoBytes: number;
    transferredBlobs: number;
    failedBlobs: number;
    plcSubmitted: boolean;
    targetActivated: boolean;
    sourceDeactivated: boolean;
}

export interface EditableImageDTO {
    alt: string;
    thumb: string;
    width?: number;
    height?: number;
}

export interface EditablePostDTO {
    uri: string;
    cid: string;
    text: string;
    langs: string[];
    images: EditableImageDTO[];
    selfLabels: string[];
    canAddSelfLabels: boolean;
    hasEmbed: boolean;
    indexedAt: string;
    editedAt?: string;
}

export interface EditPostInputDTO {
    uri: string;
    originalCid: string;
    text: string;
    textChanged: boolean;
    langs: string[];
    imageAlts: string[];
    addedSelfLabels: string[];
}

export interface EditPostResultDTO {
    uri: string;
    cid: string;
    text: string;
    editedAt: string;
    langs?: string[];
    imageAlts?: string[];
    labels?: string[];
}

export interface PostVersionsDTO {
    uri: string;
    versions: PostDTO[] | null;
}


