#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>
#import <QuartzCore/QuartzCore.h>
#include <stdlib.h>
#import "quickcapture_darwin.h"

extern char *mornstackQuickCaptureSubmit(const char *jsonPayload);
extern void mornstackShowMainWindow(void);

#pragma mark - Layout constants

static const CGFloat kPanelWidth = 600.0;
static const CGFloat kPanelHeightPlain = 218.0;
static const CGFloat kPanelHeightThumbs = 290.0;
static const CGFloat kSidePadding = 18.0;
static const CGFloat kHeaderHeight = 50.0;
static const CGFloat kFooterHeight = 52.0;
static const CGFloat kTextHeight = 104.0;
static const CGFloat kTileSize = 56.0;
static const CGFloat kTileSpacing = 8.0;
static const CGFloat kThumbBottom = kFooterHeight + 10.0;
static NSString *const kDefaultStatus = @"自动归类";

#pragma mark - Models

@interface MSImageDraft : NSObject
@property (nonatomic, strong) NSImage *thumbnail;
@property (nonatomic, copy) NSString *dataURL;
@end

@implementation MSImageDraft
@end

#pragma mark - Palette and drawing helpers

static NSColor *msHex(NSUInteger rgb, CGFloat alpha) {
    return [NSColor colorWithSRGBRed:((rgb >> 16) & 0xFF) / 255.0
                               green:((rgb >> 8) & 0xFF) / 255.0
                                blue:(rgb & 0xFF) / 255.0
                               alpha:alpha];
}

static NSFont *msFont(CGFloat size, NSFontWeight weight) {
    return [NSFont systemFontOfSize:size weight:weight];
}

// Three minimal stacked bars shared by the menu-bar icon and the panel brand mark (18x18 design grid).
static void msDrawStackGlyph(NSColor *color) {
    [color setFill];
    [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(4.5, 13.0, 9.0, 1.8) xRadius:0.9 yRadius:0.9] fill];
    [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(3.0, 9.4, 12.0, 2.0) xRadius:1.0 yRadius:1.0] fill];
    [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(2.0, 4.0, 14.0, 4.0) xRadius:1.6 yRadius:1.6] fill];
}

static NSImage *msCreateMenuBarIcon(void) {
    NSImage *image = [NSImage imageWithSize:NSMakeSize(18, 18) flipped:NO drawingHandler:^BOOL(NSRect dstRect) {
        (void)dstRect;
        msDrawStackGlyph([NSColor blackColor]);
        return YES;
    }];
    [image setTemplate:YES];
    return image;
}

static NSImage *msCreateBrandMark(CGFloat side, NSColor *color) {
    return [NSImage imageWithSize:NSMakeSize(side, side) flipped:NO drawingHandler:^BOOL(NSRect dstRect) {
        (void)dstRect;
        NSAffineTransform *t = [NSAffineTransform transform];
        [t scaleBy:side / 18.0];
        [t concat];
        msDrawStackGlyph(color);
        return YES;
    }];
}

static NSImage *msSymbol(NSString *name, NSString *fallback, CGFloat pointSize, NSFontWeight weight) {
    if (@available(macOS 11.0, *)) {
        NSImage *img = [NSImage imageWithSystemSymbolName:name accessibilityDescription:nil];
        if (!img && fallback) img = [NSImage imageWithSystemSymbolName:fallback accessibilityDescription:nil];
        if (!img) return nil;
        NSImageSymbolConfiguration *cfg = [NSImageSymbolConfiguration configurationWithPointSize:pointSize
                                                                                          weight:weight
                                                                                           scale:NSImageSymbolScaleMedium];
        return [img imageWithSymbolConfiguration:cfg];
    }
    return nil;
}

// Scales around the visual center of `layer`, accounting for its anchor point.
static CATransform3D msScaleAboutCenter(CALayer *layer, CGFloat scale) {
    CGSize size = layer.bounds.size;
    CGPoint anchor = layer.anchorPoint;
    CGFloat dx = (0.5 - anchor.x) * size.width;
    CGFloat dy = (0.5 - anchor.y) * size.height;
    CATransform3D t = CATransform3DMakeTranslation(-dx, -dy, 0);
    t = CATransform3DConcat(t, CATransform3DMakeScale(scale, scale, 1));
    return CATransform3DConcat(t, CATransform3DMakeTranslation(dx, dy, 0));
}

static NSData *msPNGDataFromImage(NSImage *img) {
    if (!img) return nil;
    CGImageRef cgRef = [img CGImageForProposedRect:NULL context:nil hints:nil];
    if (!cgRef) return nil;
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithCGImage:cgRef];
    return [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
}

// 2x thumbnail for a 56pt tile (aspect-fill, center crop).
static NSImage *msMakeThumbnail(NSImage *src) {
    NSSize target = NSMakeSize(kTileSize * 2.0, kTileSize * 2.0);
    NSImage *thumb = [[NSImage alloc] initWithSize:target];
    [thumb lockFocus];
    [[NSGraphicsContext currentContext] setImageInterpolation:NSImageInterpolationMedium];
    NSSize orig = src.size;
    if (orig.width > 0 && orig.height > 0) {
        CGFloat scale = MAX(target.width / orig.width, target.height / orig.height);
        CGFloat w = orig.width * scale;
        CGFloat h = orig.height * scale;
        [src drawInRect:NSMakeRect((target.width - w) / 2.0, (target.height - h) / 2.0, w, h)
               fromRect:NSZeroRect
              operation:NSCompositingOperationCopy
               fraction:1.0];
    }
    [thumb unlockFocus];
    return thumb;
}

static NSDictionary *msTextAttributes(NSColor *color) {
    NSMutableParagraphStyle *para = [[NSMutableParagraphStyle alloc] init];
    para.lineSpacing = 6.0;
    return @{
        NSFontAttributeName: msFont(14.0, NSFontWeightRegular),
        NSForegroundColorAttributeName: color,
        NSParagraphStyleAttributeName: para
    };
}

static NSTextField *msLabel(NSString *text, CGFloat size, NSFontWeight weight, NSColor *color) {
    NSTextField *label = [NSTextField labelWithString:text];
    label.font = msFont(size, weight);
    label.textColor = color;
    label.lineBreakMode = NSLineBreakByTruncatingTail;
    [label sizeToFit];
    return label;
}

#pragma mark - Forward declarations

@class MSQuickCaptureController;

@interface MSCapturePanel : NSPanel
@property (nonatomic, weak) MSQuickCaptureController *controller;
@end

@interface MSCaptureTextView : NSTextView
@property (nonatomic, weak) MSQuickCaptureController *controller;
@property (nonatomic, copy) NSString *placeholderString;
@end

@interface MSDropContainerView : NSView
@property (nonatomic, weak) MSQuickCaptureController *controller;
@end

#pragma mark - Icon button (header, hover fill)

@interface MSIconButton : NSButton
@property (nonatomic, assign, getter=isHovered) BOOL hovered;
- (void)updateAppearance;
@end

@implementation MSIconButton

- (instancetype)initWithFrame:(NSRect)frame symbol:(NSString *)symbol fallback:(NSString *)fallback tooltip:(NSString *)tip {
    self = [super initWithFrame:frame];
    if (self) {
        self.bordered = NO;
        self.title = @"";
        self.imagePosition = NSImageOnly;
        self.imageScaling = NSImageScaleNone;
        self.focusRingType = NSFocusRingTypeNone;
        self.toolTip = tip;
        self.image = msSymbol(symbol, fallback, 12.0, NSFontWeightMedium);
        self.wantsLayer = YES;
        self.layer.cornerRadius = 7.0;
        [self updateAppearance];
    }
    return self;
}

- (BOOL)acceptsFirstResponder { return NO; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { (void)event; return YES; }

- (void)updateAppearance {
    if (self.state == NSControlStateValueOn) {
        self.contentTintColor = msHex(0xFFFFFF, 1.0);
        self.layer.backgroundColor = msHex(0x09090B, 1.0).CGColor;
        return;
    }
    self.contentTintColor = self.hovered ? msHex(0x09090B, 1.0) : msHex(0xA1A1AA, 1.0);
    self.layer.backgroundColor = (self.hovered ? msHex(0xF4F4F5, 1.0) : [NSColor clearColor]).CGColor;
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    for (NSTrackingArea *area in [self.trackingAreas copy]) [self removeTrackingArea:area];
    [self addTrackingArea:[[NSTrackingArea alloc] initWithRect:NSZeroRect
                                                       options:NSTrackingMouseEnteredAndExited | NSTrackingActiveAlways | NSTrackingInVisibleRect
                                                         owner:self
                                                      userInfo:nil]];
}

- (void)mouseEntered:(NSEvent *)event { (void)event; self.hovered = YES; [self updateAppearance]; }
- (void)mouseExited:(NSEvent *)event { (void)event; self.hovered = NO; [self updateAppearance]; }

@end

#pragma mark - Primary button

@interface MSPrimaryButton : NSButton
@property (nonatomic, assign, getter=isHovered) BOOL hovered;
@property (nonatomic, assign, getter=isSucceeded) BOOL succeeded;
@end

@implementation MSPrimaryButton

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.bordered = NO;
        self.title = @"添加";
        self.focusRingType = NSFocusRingTypeNone;
        self.wantsLayer = YES;
    }
    return self;
}

- (BOOL)acceptsFirstResponder { return NO; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { (void)event; return YES; }
- (BOOL)wantsUpdateLayer { return NO; }

- (void)setSucceeded:(BOOL)succeeded { _succeeded = succeeded; [self setNeedsDisplay:YES]; }
- (void)setEnabled:(BOOL)enabled { [super setEnabled:enabled]; [self setNeedsDisplay:YES]; }

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    for (NSTrackingArea *area in [self.trackingAreas copy]) [self removeTrackingArea:area];
    [self addTrackingArea:[[NSTrackingArea alloc] initWithRect:NSZeroRect
                                                       options:NSTrackingMouseEnteredAndExited | NSTrackingActiveAlways | NSTrackingInVisibleRect
                                                         owner:self
                                                      userInfo:nil]];
}

- (void)mouseEntered:(NSEvent *)event { (void)event; self.hovered = YES; [self setNeedsDisplay:YES]; }
- (void)mouseExited:(NSEvent *)event { (void)event; self.hovered = NO; [self setNeedsDisplay:YES]; }

- (void)drawRect:(NSRect)dirtyRect {
    (void)dirtyRect;
    NSRect b = self.bounds;
    BOOL disabled = !self.enabled && !self.succeeded;
    NSColor *bg, *fg;
    if (disabled) {
        bg = msHex(0xF4F4F5, 1.0);
        fg = msHex(0xA1A1AA, 1.0);
    } else {
        fg = [NSColor whiteColor];
        if (self.isHighlighted && !self.succeeded) bg = msHex(0x3F3F46, 1.0);
        else if (self.hovered && !self.succeeded) bg = msHex(0x27272A, 1.0);
        else bg = msHex(0x09090B, 1.0);
    }
    [bg setFill];
    [[NSBezierPath bezierPathWithRoundedRect:b xRadius:8.0 yRadius:8.0] fill];

    NSString *label = self.succeeded ? @"已添加" : self.title;
    NSDictionary *attrs = @{NSFontAttributeName: msFont(13.0, NSFontWeightMedium), NSForegroundColorAttributeName: fg};
    NSSize ts = [label sizeWithAttributes:attrs];
    CGFloat tickW = self.succeeded ? 11.0 : 0.0;
    CGFloat gap = self.succeeded ? 6.0 : 0.0;
    CGFloat x = round((NSWidth(b) - (tickW + gap + ts.width)) / 2.0);
    CGFloat midY = NSMidY(b);
    if (self.succeeded) {
        NSBezierPath *tick = [NSBezierPath bezierPath];
        CGFloat sy = self.isFlipped ? -1.0 : 1.0;
        [tick moveToPoint:NSMakePoint(x + 0.5, midY - 0.5 * sy)];
        [tick lineToPoint:NSMakePoint(x + 4.0, midY - 4.0 * sy)];
        [tick lineToPoint:NSMakePoint(x + 10.5, midY + 3.5 * sy)];
        tick.lineWidth = 1.7;
        tick.lineCapStyle = NSLineCapStyleRound;
        tick.lineJoinStyle = NSLineJoinStyleRound;
        [fg setStroke];
        [tick stroke];
    }
    [label drawAtPoint:NSMakePoint(x + tickW + gap, round(midY - ts.height / 2.0)) withAttributes:attrs];
}

@end

#pragma mark - Segmented control (今日 / 明日)

@interface MSSegmentedControl : NSView
@property (nonatomic, assign) NSInteger selectedIndex;
@property (nonatomic, copy) void (^onChange)(NSInteger index);
- (void)setSelectedIndex:(NSInteger)index animated:(BOOL)animated;
@end

@implementation MSSegmentedControl {
    NSView *_indicator;
    NSArray<NSTextField *> *_labels;
}

static const CGFloat kSegInset = 2.0;

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.wantsLayer = YES;
        self.layer.backgroundColor = msHex(0xF4F4F5, 1.0).CGColor;
        self.layer.cornerRadius = 8.0;

        CGFloat segW = (NSWidth(frame) - kSegInset * 2.0) / 2.0;
        _indicator = [[NSView alloc] initWithFrame:NSMakeRect(kSegInset, kSegInset, segW, NSHeight(frame) - kSegInset * 2.0)];
        _indicator.wantsLayer = YES;
        _indicator.layer.backgroundColor = [NSColor whiteColor].CGColor;
        _indicator.layer.cornerRadius = 6.0;
        _indicator.layer.borderWidth = 0.5;
        _indicator.layer.borderColor = msHex(0x09090B, 0.06).CGColor;
        _indicator.layer.shadowColor = [NSColor blackColor].CGColor;
        _indicator.layer.shadowOpacity = 0.08;
        _indicator.layer.shadowRadius = 1.5;
        _indicator.layer.shadowOffset = CGSizeMake(0, -0.5);
        [self addSubview:_indicator];

        NSMutableArray *labels = [NSMutableArray array];
        NSArray *titles = @[@"今日", @"明日"];
        for (NSUInteger i = 0; i < titles.count; i++) {
            NSTextField *l = msLabel(titles[i], 12.0, NSFontWeightMedium, msHex(0x71717A, 1.0));
            l.alignment = NSTextAlignmentCenter;
            CGFloat h = NSHeight(l.frame);
            l.frame = NSMakeRect(kSegInset + segW * i, round((NSHeight(frame) - h) / 2.0), segW, h);
            [self addSubview:l];
            [labels addObject:l];
        }
        _labels = labels;
        _selectedIndex = 0;
        [self addToolTipRect:NSMakeRect(kSegInset, 0, segW, NSHeight(frame)) owner:self userData:(void *)(intptr_t)0];
        [self addToolTipRect:NSMakeRect(kSegInset + segW, 0, segW, NSHeight(frame)) owner:self userData:(void *)(intptr_t)1];
        [self applySelectionAnimated:NO];
    }
    return self;
}

- (NSString *)view:(NSView *)view stringForToolTip:(NSToolTipTag)tag point:(NSPoint)point userData:(void *)data {
    (void)view; (void)tag; (void)point;
    return ((intptr_t)data == 0) ? @"今日 ⌘1" : @"明日 ⌘2";
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event { (void)event; return YES; }
- (BOOL)mouseDownCanMoveWindow { return NO; }
- (NSView *)hitTest:(NSPoint)point { return NSPointInRect([self convertPoint:point fromView:self.superview], self.bounds) ? self : nil; }

- (void)mouseDown:(NSEvent *)event {
    NSPoint p = [self convertPoint:event.locationInWindow fromView:nil];
    NSInteger idx = p.x < NSWidth(self.bounds) / 2.0 ? 0 : 1;
    if (idx != _selectedIndex) {
        [self setSelectedIndex:idx animated:YES];
        if (self.onChange) self.onChange(idx);
    }
}

- (void)setSelectedIndex:(NSInteger)selectedIndex { [self setSelectedIndex:selectedIndex animated:NO]; }

- (void)setSelectedIndex:(NSInteger)index animated:(BOOL)animated {
    _selectedIndex = index;
    [self applySelectionAnimated:animated];
}

- (void)applySelectionAnimated:(BOOL)animated {
    CGFloat segW = (NSWidth(self.bounds) - kSegInset * 2.0) / 2.0;
    NSRect target = NSMakeRect(kSegInset + segW * _selectedIndex, kSegInset, segW, NSHeight(self.bounds) - kSegInset * 2.0);
    if (animated) {
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.22;
            ctx.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut];
            [[self->_indicator animator] setFrame:target];
        } completionHandler:nil];
    } else {
        _indicator.frame = target;
    }
    for (NSUInteger i = 0; i < _labels.count; i++) {
        _labels[i].textColor = ((NSInteger)i == _selectedIndex) ? msHex(0x09090B, 1.0) : msHex(0x71717A, 1.0);
    }
}

@end

#pragma mark - Thumbnail tile

@class MSThumbTile;

@interface MSRemoveBadge : NSButton
@end

@implementation MSRemoveBadge

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.bordered = NO;
        self.title = @"";
        self.imagePosition = NSImageOnly;
        self.imageScaling = NSImageScaleNone;
        self.image = msSymbol(@"xmark", nil, 9.0, NSFontWeightBold);
        self.contentTintColor = [NSColor whiteColor];
        self.focusRingType = NSFocusRingTypeNone;
        self.toolTip = @"移除";
        self.wantsLayer = YES;
        self.layer.backgroundColor = msHex(0x09090B, 0.85).CGColor;
        self.layer.cornerRadius = NSHeight(frame) / 2.0;
    }
    return self;
}

- (BOOL)acceptsFirstResponder { return NO; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { (void)event; return YES; }

@end

@interface MSThumbTile : NSView
@property (nonatomic, strong) MSImageDraft *draft;
@property (nonatomic, copy) void (^onRemove)(MSThumbTile *tile);
@property (nonatomic, assign) BOOL freshlyAdded;
- (void)setBadgeVisible:(BOOL)visible animated:(BOOL)animated;
- (void)playInAnimation;
@end

@implementation MSThumbTile {
    MSRemoveBadge *_badge;
}

- (instancetype)initWithDraft:(MSImageDraft *)draft {
    self = [super initWithFrame:NSMakeRect(0, 0, kTileSize, kTileSize)];
    if (self) {
        _draft = draft;
        _freshlyAdded = YES;
        self.wantsLayer = YES;
        self.layer.cornerRadius = 10.0;
        self.layer.borderWidth = 1.0;
        self.layer.borderColor = msHex(0xE4E4E7, 1.0).CGColor;
        self.layer.masksToBounds = YES;
        self.layer.contentsGravity = kCAGravityResizeAspectFill;
        self.layer.backgroundColor = msHex(0xF4F4F5, 1.0).CGColor;

        _badge = [[MSRemoveBadge alloc] initWithFrame:NSMakeRect(kTileSize - 18.0 - 4.0, kTileSize - 18.0 - 4.0, 18.0, 18.0)];
        _badge.alphaValue = 0.0;
        _badge.target = self;
        _badge.action = @selector(badgeClicked:);
        [self addSubview:_badge];
    }
    return self;
}

- (BOOL)wantsUpdateLayer { return YES; }
- (BOOL)mouseDownCanMoveWindow { return NO; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { (void)event; return YES; }

- (void)updateLayer {
    CGImageRef cg = [self.draft.thumbnail CGImageForProposedRect:NULL context:nil hints:nil];
    self.layer.contents = (__bridge id)cg;
    self.layer.contentsScale = 2.0;
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    for (NSTrackingArea *area in [self.trackingAreas copy]) [self removeTrackingArea:area];
    [self addTrackingArea:[[NSTrackingArea alloc] initWithRect:NSZeroRect
                                                       options:NSTrackingMouseEnteredAndExited | NSTrackingActiveAlways | NSTrackingInVisibleRect
                                                         owner:self
                                                      userInfo:nil]];
}

- (void)mouseEntered:(NSEvent *)event { (void)event; [self setBadgeVisible:YES animated:YES]; }
- (void)mouseExited:(NSEvent *)event { (void)event; [self setBadgeVisible:NO animated:YES]; }

- (void)setBadgeVisible:(BOOL)visible animated:(BOOL)animated {
    CGFloat alpha = visible ? 1.0 : 0.0;
    if (!animated) { _badge.alphaValue = alpha; return; }
    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
        ctx.duration = 0.12;
        [[self->_badge animator] setAlphaValue:alpha];
    } completionHandler:nil];
}

- (void)badgeClicked:(id)sender {
    (void)sender;
    if (self.onRemove) self.onRemove(self);
}

- (void)playInAnimation {
    CALayer *layer = self.layer;
    CABasicAnimation *fade = [CABasicAnimation animationWithKeyPath:@"opacity"];
    fade.fromValue = @0.0;
    fade.toValue = @1.0;
    CABasicAnimation *scale = [CABasicAnimation animationWithKeyPath:@"transform"];
    scale.fromValue = [NSValue valueWithCATransform3D:msScaleAboutCenter(layer, 0.9)];
    scale.toValue = [NSValue valueWithCATransform3D:CATransform3DIdentity];
    CAAnimationGroup *group = [CAAnimationGroup animation];
    group.animations = @[fade, scale];
    group.duration = 0.2;
    group.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut];
    [layer addAnimation:group forKey:@"ms.in"];
}

@end

#pragma mark - Drop overlay

@interface MSDropOverlayView : NSView
@end

@implementation MSDropOverlayView {
    CAShapeLayer *_border;
    NSImageView *_icon;
    NSTextField *_label;
}

- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (self) {
        self.wantsLayer = YES;
        self.layer.backgroundColor = msHex(0xFFFFFF, 0.94).CGColor;
        self.layer.cornerRadius = 12.0;

        _border = [CAShapeLayer layer];
        _border.fillColor = NULL;
        _border.strokeColor = msHex(0xA1A1AA, 1.0).CGColor;
        _border.lineWidth = 1.5;
        _border.lineDashPattern = @[@6, @4];
        [self.layer addSublayer:_border];

        _icon = [[NSImageView alloc] initWithFrame:NSMakeRect(0, 0, 24, 24)];
        _icon.image = msSymbol(@"photo", nil, 20.0, NSFontWeightRegular);
        _icon.contentTintColor = msHex(0x71717A, 1.0);
        _label = msLabel(@"松开以添加截图", 13.0, NSFontWeightMedium, msHex(0x71717A, 1.0));
        [self addSubview:_icon];
        [self addSubview:_label];
        self.autoresizesSubviews = NO;
        [self layoutContent];
    }
    return self;
}

- (NSView *)hitTest:(NSPoint)point { (void)point; return nil; }

- (void)layoutContent {
    NSRect b = self.bounds;
    CGFloat labelH = NSHeight(_label.frame), iconH = 24.0, gap = 8.0;
    CGFloat total = iconH + gap + labelH;
    CGFloat top = NSMidY(b) + total / 2.0;
    _icon.frame = NSMakeRect(round(NSMidX(b) - 12.0), round(top - iconH), 24.0, iconH);
    _label.frame = NSMakeRect(round(NSMidX(b) - NSWidth(_label.frame) / 2.0), round(top - iconH - gap - labelH), NSWidth(_label.frame), labelH);
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _border.frame = b;
    CGPathRef path = CGPathCreateWithRoundedRect(CGRectInset(b, 0.75, 0.75), 11.25, 11.25, NULL);
    _border.path = path;
    CGPathRelease(path);
    [CATransaction commit];
}

- (void)setFrameSize:(NSSize)newSize {
    [super setFrameSize:newSize];
    [self layoutContent];
}

@end

@interface MSQuickCaptureController : NSObject <NSWindowDelegate, NSTextViewDelegate>
@property (nonatomic, strong) NSStatusItem *statusItem;
@property (nonatomic, strong) MSCapturePanel *panel;
@property (nonatomic, strong) MSIconButton *pinButton;
@property (nonatomic, strong) MSDropContainerView *container;
@property (nonatomic, strong) NSView *card;
@property (nonatomic, strong) MSCaptureTextView *textView;
@property (nonatomic, strong) NSScrollView *textScroll;
@property (nonatomic, strong) NSScrollView *thumbScroll;
@property (nonatomic, strong) NSView *thumbDoc;
@property (nonatomic, strong) NSMutableArray<MSThumbTile *> *tiles;
@property (nonatomic, strong) MSSegmentedControl *segmented;
@property (nonatomic, strong) MSPrimaryButton *submitBtn;
@property (nonatomic, strong) NSTextField *statusLabel;
@property (nonatomic, strong) MSDropOverlayView *dropOverlay;
@property (nonatomic, strong) NSMutableArray<MSImageDraft *> *drafts;
@property (nonatomic, strong) NSTimer *shakeTimer;
@property (nonatomic, assign) NSPoint shakeBase;
@property (nonatomic, assign) BOOL pickToday;
@property (nonatomic, assign) BOOL isShowing;
@property (nonatomic, assign) BOOL submitting;
@property (nonatomic, assign) BOOL succeeded;
- (void)togglePanel;
- (void)hidePanel;
- (void)submitCapture;
- (void)selectBucketToday:(BOOL)today;
- (BOOL)dragHasFiles:(NSPasteboard *)pb;
- (void)setDropOverlayVisible:(BOOL)visible;
- (BOOL)handlePasteFromPasteboard:(NSPasteboard *)pb;
- (void)handleDroppedFileURLs:(NSArray<NSURL *> *)urls;
@end

#pragma mark - Panel, text view, drop container

@implementation MSCapturePanel

- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }

- (void)cancelOperation:(id)sender {
    (void)sender;
    [self.controller hidePanel];
}

- (BOOL)performKeyEquivalent:(NSEvent *)event {
    NSEventModifierFlags flags = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask;
    NSString *chars = event.charactersIgnoringModifiers.lowercaseString;
    if (flags == NSEventModifierFlagCommand) {
        if ([chars isEqualToString:@"v"]) {
            if ([self.controller handlePasteFromPasteboard:[NSPasteboard generalPasteboard]]) {
                return YES;
            }
            return [NSApp sendAction:@selector(paste:) to:nil from:self];
        }
        if ([chars isEqualToString:@"c"]) return [NSApp sendAction:@selector(copy:) to:nil from:self];
        if ([chars isEqualToString:@"x"]) return [NSApp sendAction:@selector(cut:) to:nil from:self];
        if ([chars isEqualToString:@"a"]) return [NSApp sendAction:@selector(selectAll:) to:nil from:self];
        if ([chars isEqualToString:@"z"]) return [NSApp sendAction:@selector(undo:) to:nil from:self];
        if ([chars isEqualToString:@"1"]) { [self.controller selectBucketToday:YES]; return YES; }
        if ([chars isEqualToString:@"2"]) { [self.controller selectBucketToday:NO]; return YES; }
        if (event.keyCode == 36 || event.keyCode == 76) { // Return / Enter
            [self.controller submitCapture];
            return YES;
        }
    }
    if (event.keyCode == 53) { // Escape
        [self.controller hidePanel];
        return YES;
    }
    return [super performKeyEquivalent:event];
}

@end

@implementation MSCaptureTextView

- (BOOL)needsPanelToBecomeKey { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { (void)event; return YES; }

- (void)drawRect:(NSRect)dirtyRect {
    [super drawRect:dirtyRect];
    if (self.string.length == 0 && !self.hasMarkedText && self.placeholderString.length > 0) {
        NSPoint origin = self.textContainerOrigin;
        origin.x += self.textContainer.lineFragmentPadding;
        NSRect r = NSMakeRect(origin.x, origin.y, MAX(0, NSWidth(self.bounds) - origin.x * 2.0), 28.0);
        [self.placeholderString drawInRect:r withAttributes:msTextAttributes(msHex(0xA1A1AA, 1.0))];
    }
}

- (void)didChangeText {
    [super didChangeText];
    [self setNeedsDisplay:YES];
}

- (void)setMarkedText:(id)string selectedRange:(NSRange)selectedRange replacementRange:(NSRange)replacementRange {
    [super setMarkedText:string selectedRange:selectedRange replacementRange:replacementRange];
    [self setNeedsDisplay:YES];
}

- (void)unmarkText {
    [super unmarkText];
    [self setNeedsDisplay:YES];
}

- (void)paste:(id)sender {
    if ([self.controller handlePasteFromPasteboard:[NSPasteboard generalPasteboard]]) {
        return;
    }
    [super paste:sender];
}

- (void)keyDown:(NSEvent *)event {
    NSEventModifierFlags flags = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask;
    if (event.keyCode == 53) { // ESC
        [self.controller hidePanel];
        return;
    }
    if ((flags & NSEventModifierFlagCommand) && (event.keyCode == 36 || event.keyCode == 76)) {
        [self.controller submitCapture];
        return;
    }
    [super keyDown:event];
}

// File drags landing on the text area behave exactly like drops on the card.
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)sender {
    if ([self.controller dragHasFiles:[sender draggingPasteboard]]) {
        [self.controller setDropOverlayVisible:YES];
        return NSDragOperationCopy;
    }
    return [super draggingEntered:sender];
}

- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)sender {
    if ([self.controller dragHasFiles:[sender draggingPasteboard]]) return NSDragOperationCopy;
    return [super draggingUpdated:sender];
}

- (void)draggingExited:(id<NSDraggingInfo>)sender {
    [self.controller setDropOverlayVisible:NO];
    [super draggingExited:sender];
}

- (BOOL)prepareForDragOperation:(id<NSDraggingInfo>)sender {
    if ([self.controller dragHasFiles:[sender draggingPasteboard]]) return YES;
    return [super prepareForDragOperation:sender];
}

- (BOOL)performDragOperation:(id<NSDraggingInfo>)sender {
    NSPasteboard *pb = [sender draggingPasteboard];
    if ([self.controller dragHasFiles:pb]) {
        [self.controller setDropOverlayVisible:NO];
        NSArray<NSURL *> *urls = [pb readObjectsForClasses:@[[NSURL class]]
                                                   options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
        if (urls.count > 0) [self.controller handleDroppedFileURLs:urls];
        return YES;
    }
    return [super performDragOperation:sender];
}

@end

@implementation MSDropContainerView

- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)sender {
    if ([self.controller dragHasFiles:[sender draggingPasteboard]]) {
        [self.controller setDropOverlayVisible:YES];
        return NSDragOperationCopy;
    }
    return NSDragOperationNone;
}

- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)sender {
    return [self.controller dragHasFiles:[sender draggingPasteboard]] ? NSDragOperationCopy : NSDragOperationNone;
}

- (void)draggingExited:(id<NSDraggingInfo>)sender {
    (void)sender;
    [self.controller setDropOverlayVisible:NO];
}

- (void)draggingEnded:(id<NSDraggingInfo>)sender {
    (void)sender;
    [self.controller setDropOverlayVisible:NO];
}

- (BOOL)performDragOperation:(id<NSDraggingInfo>)sender {
    [self.controller setDropOverlayVisible:NO];
    NSPasteboard *pb = [sender draggingPasteboard];
    NSArray<NSURL *> *urls = [pb readObjectsForClasses:@[[NSURL class]]
                                               options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
    if (urls.count > 0) {
        [self.controller handleDroppedFileURLs:urls];
        return YES;
    }
    return NO;
}

@end

#pragma mark - Controller

static MSQuickCaptureController *gController = nil;
static EventHotKeyRef gHotKeyRef = NULL;
static EventHandlerRef gHotKeyHandlerRef = NULL;

static OSStatus msHotKeyHandler(EventHandlerCallRef nextHandler, EventRef theEvent, void *userData) {
    (void)nextHandler;
    (void)theEvent;
    (void)userData;
    dispatch_async(dispatch_get_main_queue(), ^{
        [gController togglePanel];
    });
    return noErr;
}

@implementation MSQuickCaptureController

- (instancetype)init {
    self = [super init];
    if (self) {
        _drafts = [NSMutableArray array];
        _tiles = [NSMutableArray array];
        _pickToday = NO; // Default: Tomorrow
    }
    return self;
}

#pragma mark Status item

- (void)setupStatusItem {
    self.statusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength];
    if (self.statusItem.button) {
        self.statusItem.button.image = msCreateMenuBarIcon();
        self.statusItem.button.toolTip = @"快速收集 ⌘⇧M";
    }

    NSMenu *menu = [[NSMenu alloc] init];
    NSMenuItem *captureItem = [[NSMenuItem alloc] initWithTitle:@"快速收集"
                                                         action:@selector(menuQuickCapture:)
                                                  keyEquivalent:@"M"];
    captureItem.keyEquivalentModifierMask = NSEventModifierFlagCommand | NSEventModifierFlagShift;
    captureItem.target = self;
    [menu addItem:captureItem];

    NSMenuItem *openItem = [[NSMenuItem alloc] initWithTitle:@"打开主窗口"
                                                      action:@selector(menuOpenMain:)
                                               keyEquivalent:@""];
    openItem.target = self;
    [menu addItem:openItem];

    [menu addItem:[NSMenuItem separatorItem]];

    NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"退出 Mornstack"
                                                      action:@selector(menuQuit:)
                                               keyEquivalent:@"q"];
    quitItem.target = self;
    [menu addItem:quitItem];

    self.statusItem.menu = menu;
}

- (void)menuQuickCapture:(id)sender {
    (void)sender;
    [self togglePanel];
}

- (void)menuOpenMain:(id)sender {
    (void)sender;
    if (![self isPanelPinned]) {
        [self hidePanel];
    }
    [NSApp activateIgnoringOtherApps:YES];
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        mornstackShowMainWindow();
    });
}

- (void)menuQuit:(id)sender {
    (void)sender;
    [NSApp terminate:nil];
}

#pragma mark Panel construction

- (void)ensurePanel {
    if (self.panel) return;

    const CGFloat W = kPanelWidth;
    const CGFloat H = kPanelHeightPlain;
    NSRect frame = NSMakeRect(0, 0, W, H);
    MSCapturePanel *panel = [[MSCapturePanel alloc] initWithContentRect:frame
                                                              styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                                                backing:NSBackingStoreBuffered
                                                                  defer:NO];
    panel.controller = self;
    panel.delegate = self;
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.hasShadow = YES;
    panel.floatingPanel = YES;
    panel.becomesKeyOnlyIfNeeded = NO;
    panel.level = NSFloatingWindowLevel;
    panel.hidesOnDeactivate = NO;
    panel.canHide = NO;
    panel.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                               NSWindowCollectionBehaviorFullScreenAuxiliary |
                               NSWindowCollectionBehaviorTransient;
    panel.movableByWindowBackground = YES;

    MSDropContainerView *container = [[MSDropContainerView alloc] initWithFrame:frame];
    container.controller = self;
    container.wantsLayer = YES;
    [container registerForDraggedTypes:@[NSPasteboardTypeFileURL]];
    panel.contentView = container;

    NSView *card = [[NSView alloc] initWithFrame:container.bounds];
    card.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    card.wantsLayer = YES;
    card.layer.backgroundColor = msHex(0xFFFFFF, 1.0).CGColor;
    card.layer.cornerRadius = 16.0;
    card.layer.borderWidth = 1.0;
    card.layer.borderColor = msHex(0xE4E4E7, 1.0).CGColor;
    card.layer.masksToBounds = YES;
    [container addSubview:card];

    // Header: pinned to top.
    NSView *header = [[NSView alloc] initWithFrame:NSMakeRect(0, H - kHeaderHeight, W, kHeaderHeight)];
    header.autoresizingMask = NSViewWidthSizable | NSViewMinYMargin;

    NSImageView *brand = [[NSImageView alloc] initWithFrame:NSMakeRect(kSidePadding - 16.0 * 2.0 / 18.0, (kHeaderHeight - 16.0) / 2.0, 16, 16)];
    brand.image = msCreateBrandMark(16.0, msHex(0x09090B, 1.0));
    [header addSubview:brand];

    NSTextField *title = msLabel(@"快速收集", 14.0, NSFontWeightSemibold, msHex(0x09090B, 1.0));
    title.frame = NSMakeRect(kSidePadding + 16.0 + 8.0, round((kHeaderHeight - NSHeight(title.frame)) / 2.0),
                             NSWidth(title.frame), NSHeight(title.frame));
    [header addSubview:title];

    CGFloat btn = 26.0;
    CGFloat btnGap = 4.0;
    CGFloat btnY = (kHeaderHeight - btn) / 2.0;
    MSIconButton *closeBtn = [[MSIconButton alloc] initWithFrame:NSMakeRect(W - kSidePadding - btn, btnY, btn, btn)
                                                          symbol:@"xmark" fallback:nil tooltip:@"关闭 Esc"];
    closeBtn.target = self;
    closeBtn.action = @selector(hidePanel);
    closeBtn.autoresizingMask = NSViewMinXMargin;
    [header addSubview:closeBtn];

    MSIconButton *openBtn = [[MSIconButton alloc] initWithFrame:NSMakeRect(NSMinX(closeBtn.frame) - btnGap - btn, btnY, btn, btn)
                                                         symbol:@"arrow.up.forward.app" fallback:@"arrow.up.right.square"
                                                        tooltip:@"打开主窗口"];
    openBtn.target = self;
    openBtn.action = @selector(menuOpenMain:);
    openBtn.autoresizingMask = NSViewMinXMargin;
    [header addSubview:openBtn];

    MSIconButton *pinBtn = [[MSIconButton alloc] initWithFrame:NSMakeRect(NSMinX(openBtn.frame) - btnGap - btn, btnY, btn, btn)
                                                        symbol:@"pin" fallback:nil tooltip:@"置顶"];
    [pinBtn setButtonType:NSButtonTypePushOnPushOff];
    [pinBtn setAccessibilityLabel:@"窗口置顶"];
    pinBtn.target = self;
    pinBtn.action = @selector(changePanelPin:);
    pinBtn.autoresizingMask = NSViewMinXMargin;
    [header addSubview:pinBtn];
    self.pinButton = pinBtn;
    [card addSubview:header];

    // Text input: pinned to top.
    CGFloat textY = H - kHeaderHeight - kTextHeight;
    NSScrollView *scroll = [[NSScrollView alloc] initWithFrame:NSMakeRect(kSidePadding - 2.0, textY, W - (kSidePadding - 2.0) * 2.0, kTextHeight)];
    scroll.autoresizingMask = NSViewWidthSizable | NSViewMinYMargin;
    scroll.hasVerticalScroller = YES;
    scroll.hasHorizontalScroller = NO;
    scroll.autohidesScrollers = YES;
    scroll.scrollerStyle = NSScrollerStyleOverlay;
    scroll.borderType = NSNoBorder;
    scroll.drawsBackground = NO;

    NSSize contentSize = scroll.contentSize;
    MSCaptureTextView *tv = [[MSCaptureTextView alloc] initWithFrame:NSMakeRect(0, 0, contentSize.width, contentSize.height)];
    tv.controller = self;
    tv.delegate = self;
    tv.drawsBackground = NO;
    tv.richText = NO;
    tv.importsGraphics = NO;
    tv.allowsUndo = YES;
    tv.font = msFont(14.0, NSFontWeightRegular);
    tv.textColor = msHex(0x09090B, 1.0);
    tv.insertionPointColor = msHex(0x09090B, 1.0);
    NSDictionary *attrs = msTextAttributes(msHex(0x09090B, 1.0));
    tv.defaultParagraphStyle = attrs[NSParagraphStyleAttributeName];
    tv.typingAttributes = attrs;
    tv.textContainerInset = NSMakeSize(2.0, 2.0);
    tv.textContainer.lineFragmentPadding = 0.0;
    tv.textContainer.widthTracksTextView = YES;
    tv.minSize = NSMakeSize(0, contentSize.height);
    tv.maxSize = NSMakeSize(CGFLOAT_MAX, CGFLOAT_MAX);
    tv.verticallyResizable = YES;
    tv.horizontallyResizable = NO;
    tv.autoresizingMask = NSViewWidthSizable;
    tv.placeholderString = @"粘贴聊天记录或截图…";
    scroll.documentView = tv;
    [card addSubview:scroll];
    self.textScroll = scroll;
    self.textView = tv;

    // Thumbnail row: pinned to bottom, hidden until drafts exist.
    NSScrollView *thumbScroll = [[NSScrollView alloc] initWithFrame:NSMakeRect(kSidePadding, kThumbBottom, W - kSidePadding * 2.0, kTileSize)];
    thumbScroll.autoresizingMask = NSViewWidthSizable | NSViewMaxYMargin;
    thumbScroll.drawsBackground = NO;
    thumbScroll.borderType = NSNoBorder;
    thumbScroll.hasVerticalScroller = NO;
    thumbScroll.hasHorizontalScroller = YES;
    thumbScroll.autohidesScrollers = YES;
    thumbScroll.scrollerStyle = NSScrollerStyleOverlay;
    thumbScroll.verticalScrollElasticity = NSScrollElasticityNone;
    thumbScroll.hidden = YES;
    thumbScroll.alphaValue = 0.0;
    NSView *doc = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, W - kSidePadding * 2.0, kTileSize)];
    thumbScroll.documentView = doc;
    [card addSubview:thumbScroll];
    self.thumbScroll = thumbScroll;
    self.thumbDoc = doc;

    // Footer: pinned to bottom.
    NSView *footer = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, W, kFooterHeight)];
    footer.autoresizingMask = NSViewWidthSizable | NSViewMaxYMargin;

    NSView *hairline = [[NSView alloc] initWithFrame:NSMakeRect(0, kFooterHeight - 1.0, W, 1.0)];
    hairline.autoresizingMask = NSViewWidthSizable;
    hairline.wantsLayer = YES;
    hairline.layer.backgroundColor = msHex(0xF4F4F5, 1.0).CGColor;
    [footer addSubview:hairline];

    CGFloat footerMid = (kFooterHeight - 1.0) / 2.0;
    MSSegmentedControl *seg = [[MSSegmentedControl alloc] initWithFrame:NSMakeRect(kSidePadding, round(footerMid - 14.0), 112, 28)];
    __weak typeof(self) weakSelf = self;
    seg.onChange = ^(NSInteger index) {
        weakSelf.pickToday = (index == 0);
    };
    [footer addSubview:seg];
    self.segmented = seg;

    CGFloat btnW = 72.0, btnH = 30.0;
    MSPrimaryButton *submit = [[MSPrimaryButton alloc] initWithFrame:NSMakeRect(W - kSidePadding - btnW, round(footerMid - btnH / 2.0), btnW, btnH)];
    submit.autoresizingMask = NSViewMinXMargin;
    submit.target = self;
    submit.action = @selector(submitCapture);
    [footer addSubview:submit];
    self.submitBtn = submit;

    NSTextField *hint = msLabel(@"⌘↩", 12.0, NSFontWeightRegular, msHex(0xA1A1AA, 1.0));
    CGFloat hintW = NSWidth(hint.frame), hintH = NSHeight(hint.frame);
    hint.autoresizingMask = NSViewMinXMargin;
    hint.frame = NSMakeRect(NSMinX(submit.frame) - 10.0 - hintW, round(footerMid - hintH / 2.0), hintW, hintH);
    [footer addSubview:hint];

    NSTextField *status = msLabel(kDefaultStatus, 12.0, NSFontWeightRegular, msHex(0xA1A1AA, 1.0));
    CGFloat statusX = kSidePadding + 112.0 + 14.0;
    CGFloat statusH = NSHeight(status.frame);
    status.frame = NSMakeRect(statusX, round(footerMid - statusH / 2.0), NSMinX(hint.frame) - 12.0 - statusX, statusH);
    status.autoresizingMask = NSViewWidthSizable;
    [footer addSubview:status];
    self.statusLabel = status;
    [card addSubview:footer];

    // Drag overlay, above everything.
    MSDropOverlayView *overlay = [[MSDropOverlayView alloc] initWithFrame:NSInsetRect(card.bounds, 8.0, 8.0)];
    overlay.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    overlay.alphaValue = 0.0;
    [card addSubview:overlay];
    self.dropOverlay = overlay;

    self.container = container;
    self.card = card;
    self.panel = panel;
    self.segmented.selectedIndex = self.pickToday ? 0 : 1;
    [self updateSubmitState];
}

#pragma mark Bucket

- (void)setPickToday:(BOOL)pickToday {
    _pickToday = pickToday;
}

- (void)selectBucketToday:(BOOL)today {
    self.pickToday = today;
    [self.segmented setSelectedIndex:today ? 0 : 1 animated:YES];
}

#pragma mark Status and submit state

- (void)setStatus:(NSString *)text error:(BOOL)isError {
    self.statusLabel.stringValue = text;
    self.statusLabel.textColor = isError ? msHex(0xDC2626, 1.0) : msHex(0xA1A1AA, 1.0);
}

- (void)resetStatus {
    [self setStatus:kDefaultStatus error:NO];
}

- (void)updateSubmitState {
    NSString *trimmed = [self.textView.string ?: @"" stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    BOOL hasContent = trimmed.length > 0 || self.drafts.count > 0;
    self.submitBtn.enabled = hasContent && !self.succeeded;
}

- (void)textDidChange:(NSNotification *)notification {
    (void)notification;
    if (!self.succeeded && [self.statusLabel.stringValue isNotEqualTo:kDefaultStatus]) {
        [self resetStatus];
    }
    [self updateSubmitState];
}

#pragma mark Thumbnails and drafts

- (void)layoutTilesAnimated:(BOOL)animated {
    CGFloat x = 0;
    NSMutableArray<NSValue *> *targets = [NSMutableArray array];
    for (NSUInteger i = 0; i < self.tiles.count; i++) {
        [targets addObject:[NSValue valueWithRect:NSMakeRect(x, 0, kTileSize, kTileSize)]];
        x += kTileSize + kTileSpacing;
    }
    CGFloat contentW = self.tiles.count > 0 ? x - kTileSpacing : 0;
    CGFloat docW = MAX(contentW, NSWidth(self.thumbScroll.contentView.bounds));
    self.thumbDoc.frame = NSMakeRect(0, 0, docW, kTileSize);

    void (^place)(void) = ^{
        for (NSUInteger i = 0; i < self.tiles.count; i++) {
            MSThumbTile *tile = self.tiles[i];
            NSRect target = targets[i].rectValue;
            if (tile.freshlyAdded) {
                tile.frame = target;
            } else if (animated) {
                [[tile animator] setFrame:target];
            } else {
                tile.frame = target;
            }
        }
    };
    if (animated) {
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.2;
            ctx.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut];
            place();
        } completionHandler:nil];
    } else {
        place();
    }
}

- (void)applyLayoutAnimated:(BOOL)animated {
    BOOL hasThumbs = self.drafts.count > 0;
    CGFloat height = hasThumbs ? kPanelHeightThumbs : kPanelHeightPlain;
    animated = animated && self.panel.isVisible;

    NSRect frame = self.panel.frame;
    CGFloat delta = height - frame.size.height;
    BOOL resize = fabs(delta) > 0.5;
    if (resize) {
        frame.origin.y -= delta; // keep the top edge fixed
        frame.size.height = height;
    }

    if (hasThumbs) self.thumbScroll.hidden = NO;
    CGFloat thumbAlpha = hasThumbs ? 1.0 : 0.0;

    if (animated) {
        [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
            ctx.duration = 0.2;
            ctx.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut];
            if (resize) [[self.panel animator] setFrame:frame display:YES];
            [[self.thumbScroll animator] setAlphaValue:thumbAlpha];
        } completionHandler:^{
            if (self.drafts.count == 0) self.thumbScroll.hidden = YES;
            [self.panel invalidateShadow];
        }];
    } else {
        if (resize) [self.panel setFrame:frame display:YES];
        self.thumbScroll.alphaValue = thumbAlpha;
        self.thumbScroll.hidden = !hasThumbs;
        [self.panel invalidateShadow];
    }
}

- (void)addDraft:(MSImageDraft *)draft {
    [self.drafts addObject:draft];

    MSThumbTile *tile = [[MSThumbTile alloc] initWithDraft:draft];
    __weak typeof(self) weakSelf = self;
    tile.onRemove = ^(MSThumbTile *t) { [weakSelf removeTile:t]; };
    [self.thumbDoc addSubview:tile];
    [self.tiles addObject:tile];

    [self layoutTilesAnimated:NO];
    tile.freshlyAdded = NO;
    [tile playInAnimation];
    [self applyLayoutAnimated:YES];
    [self updateSubmitState];

    // Reveal the newest tile when the row overflows.
    CGFloat overflow = NSWidth(self.thumbDoc.frame) - NSWidth(self.thumbScroll.contentView.bounds);
    if (overflow > 0) {
        [self.thumbScroll.contentView scrollToPoint:NSMakePoint(overflow, 0)];
        [self.thumbScroll reflectScrolledClipView:self.thumbScroll.contentView];
    }
}

- (void)removeTile:(MSThumbTile *)tile {
    NSUInteger idx = [self.tiles indexOfObject:tile];
    if (idx == NSNotFound) return;
    [self.tiles removeObjectAtIndex:idx];
    [self.drafts removeObject:tile.draft];

    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
        ctx.duration = 0.15;
        [[tile animator] setAlphaValue:0.0];
    } completionHandler:^{
        [tile removeFromSuperview];
    }];
    [self layoutTilesAnimated:YES];
    [self applyLayoutAnimated:YES];
    [self updateSubmitState];
}

- (void)clearDrafts {
    for (MSThumbTile *tile in self.tiles) [tile removeFromSuperview];
    [self.tiles removeAllObjects];
    [self.drafts removeAllObjects];
    [self layoutTilesAnimated:NO];
}

- (void)appendImageData:(NSData *)data mime:(NSString *)mime {
    if (!data || data.length == 0 || data.length > 10 * 1024 * 1024) return;
    if (self.drafts.count >= 16) {
        [self setStatus:@"最多附带 16 张截图" error:YES];
        return;
    }
    NSImage *img = [[NSImage alloc] initWithData:data];
    if (!img) return;
    NSData *payloadData = data;
    NSString *finalMime = mime;
    if (![finalMime isEqualToString:@"image/png"] &&
        ![finalMime isEqualToString:@"image/jpeg"] &&
        ![finalMime isEqualToString:@"image/gif"]) {
        payloadData = msPNGDataFromImage(img);
        finalMime = @"image/png";
    }
    if (!payloadData) return;

    MSImageDraft *draft = [[MSImageDraft alloc] init];
    draft.thumbnail = msMakeThumbnail(img);
    draft.dataURL = [NSString stringWithFormat:@"data:%@;base64,%@",
                     finalMime,
                     [payloadData base64EncodedStringWithOptions:0]];
    [self resetStatus];
    [self addDraft:draft];
}

#pragma mark Drag and drop

- (BOOL)dragHasFiles:(NSPasteboard *)pb {
    return [pb canReadObjectForClasses:@[[NSURL class]] options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
}

- (void)setDropOverlayVisible:(BOOL)visible {
    if (!self.dropOverlay) return;
    CGFloat alpha = visible ? 1.0 : 0.0;
    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
        ctx.duration = 0.15;
        ctx.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut];
        [[self.dropOverlay animator] setAlphaValue:alpha];
    } completionHandler:nil];
}

- (void)handleDroppedFileURLs:(NSArray<NSURL *> *)urls {
    for (NSURL *url in urls) {
        NSString *ext = url.pathExtension.lowercaseString;
        NSString *mime = nil;
        if ([ext isEqualToString:@"png"]) mime = @"image/png";
        else if ([ext isEqualToString:@"jpg"] || [ext isEqualToString:@"jpeg"]) mime = @"image/jpeg";
        else if ([ext isEqualToString:@"gif"]) mime = @"image/gif";
        if (!mime) continue;
        NSData *data = [NSData dataWithContentsOfURL:url];
        if (data) [self appendImageData:data mime:mime];
    }
}

- (BOOL)handlePasteFromPasteboard:(NSPasteboard *)pb {
    if (!pb) return NO;
    BOOL addedImage = NO;

    NSArray<NSURL *> *urls = [pb readObjectsForClasses:@[[NSURL class]]
                                               options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
    if (urls.count > 0) {
        NSUInteger before = self.drafts.count;
        [self handleDroppedFileURLs:urls];
        if (self.drafts.count > before) {
            addedImage = YES;
        }
    }

    if (!addedImage) {
        NSData *png = [pb dataForType:NSPasteboardTypePNG];
        if (png.length > 0) {
            [self appendImageData:png mime:@"image/png"];
            addedImage = YES;
        } else {
            NSData *tiff = [pb dataForType:NSPasteboardTypeTIFF];
            if (tiff.length > 0) {
                [self appendImageData:tiff mime:@"image/tiff"];
                addedImage = YES;
            }
        }
    }

    NSString *plainText = [pb stringForType:NSPasteboardTypeString];
    if (addedImage) {
        // If clipboard also carried non-filename chat text, let text paste through too.
        if (plainText.length > 0 && urls.count == 0) {
            [self.textView insertText:plainText replacementRange:self.textView.selectedRange];
            [self updateSubmitState];
        }
        return YES;
    }
    return NO;
}

#pragma mark Show / hide

- (BOOL)isPanelPinned {
    return self.pinButton.state == NSControlStateValueOn;
}

- (void)changePanelPin:(MSIconButton *)button {
    BOOL pinned = [self isPanelPinned];
    button.image = msSymbol(pinned ? @"pin.fill" : @"pin", @"pin", 12.0, NSFontWeightMedium);
    button.toolTip = pinned ? @"取消置顶" : @"置顶";
    [button updateAppearance];
    if (!pinned && !self.panel.isKeyWindow) {
        [self hidePanel];
    }
}

- (void)togglePanel {
    [self ensurePanel];
    if (self.isShowing && self.panel.isVisible) {
        [self hidePanel];
    } else {
        [self showPanel];
    }
}

- (void)stopShake {
    if (!self.shakeTimer) return;
    [self.shakeTimer invalidate];
    self.shakeTimer = nil;
    [self.panel setFrameOrigin:self.shakeBase];
}

- (void)showPanel {
    [self ensurePanel];
    [self stopShake];
    if (!self.succeeded) [self resetStatus];

    NSPoint mouse = [NSEvent mouseLocation];
    NSScreen *screen = nil;
    for (NSScreen *candidate in [NSScreen screens]) {
        if (NSPointInRect(mouse, candidate.frame)) {
            screen = candidate;
            break;
        }
    }
    if (!screen) {
        screen = [NSScreen mainScreen] ?: [NSScreen screens].firstObject;
    }
    NSRect visible = screen ? screen.visibleFrame : NSMakeRect(0, 0, 1440, 900);
    NSRect target = self.panel.frame;
    target.origin.x = round(NSMidX(visible) - target.size.width / 2.0);
    target.origin.y = round(NSMaxY(visible) - target.size.height - visible.size.height * 0.16);

    NSRect start = target;
    start.origin.y -= 8.0; // slides up into place
    [self.panel setFrame:start display:NO];
    self.panel.alphaValue = 0.0;
    self.isShowing = YES;

    CALayer *layer = self.container.layer;
    [layer removeAnimationForKey:@"ms.hide"];
    layer.sublayerTransform = CATransform3DIdentity;

    // Non-activating floating panel: order front and make key WITHOUT activating
    // NSApp, so Mornstack's main window is never pulled forward or across Spaces.
    [self.panel orderFrontRegardless];
    [self.panel makeKeyWindow];
    [self.panel makeFirstResponder:self.textView];

    CASpringAnimation *spring = [CASpringAnimation animationWithKeyPath:@"sublayerTransform"];
    spring.fromValue = [NSValue valueWithCATransform3D:msScaleAboutCenter(layer, 0.97)];
    spring.toValue = [NSValue valueWithCATransform3D:CATransform3DIdentity];
    spring.mass = 1.0;
    spring.stiffness = 360.0;
    spring.damping = 26.0;
    spring.duration = MIN(spring.settlingDuration, 0.45);
    [layer addAnimation:spring forKey:@"ms.show"];

    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
        ctx.duration = 0.18;
        ctx.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseOut];
        [[self.panel animator] setFrame:target display:YES];
        [[self.panel animator] setAlphaValue:1.0];
    } completionHandler:^{
        [self.panel invalidateShadow];
    }];
}

- (void)hidePanel {
    [self hidePanelWithCompletion:nil];
}

- (void)hidePanelWithCompletion:(void (^)(void))completion {
    if (!self.panel || !self.isShowing) {
        if (completion) completion();
        return;
    }
    self.isShowing = NO;
    [self stopShake];

    NSRect endFrame = self.panel.frame;
    endFrame.origin.y -= 6.0;

    CALayer *layer = self.container.layer;
    CABasicAnimation *shrink = [CABasicAnimation animationWithKeyPath:@"sublayerTransform"];
    shrink.fromValue = [NSValue valueWithCATransform3D:CATransform3DIdentity];
    shrink.toValue = [NSValue valueWithCATransform3D:msScaleAboutCenter(layer, 0.985)];
    shrink.duration = 0.14;
    shrink.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseIn];
    shrink.fillMode = kCAFillModeForwards;
    shrink.removedOnCompletion = NO;
    [layer addAnimation:shrink forKey:@"ms.hide"];

    [NSAnimationContext runAnimationGroup:^(NSAnimationContext *ctx) {
        ctx.duration = 0.14;
        ctx.timingFunction = [CAMediaTimingFunction functionWithName:kCAMediaTimingFunctionEaseIn];
        [[self.panel animator] setFrame:endFrame display:YES];
        [[self.panel animator] setAlphaValue:0.0];
    } completionHandler:^{
        if (!self.isShowing) {
            [self.panel orderOut:nil];
            [layer removeAnimationForKey:@"ms.hide"];
        }
        if (completion) completion();
    }];
}

- (void)windowDidResignKey:(NSNotification *)notification {
    (void)notification;
    if (self.isShowing && ![self isPanelPinned]) {
        [self hidePanel];
    }
}

#pragma mark Submit

- (void)shakePanel {
    if (!self.panel.isVisible) return;
    if (self.shakeTimer) {
        [self.shakeTimer invalidate];
        self.shakeTimer = nil;
        [self.panel setFrameOrigin:self.shakeBase];
    }
    self.shakeBase = self.panel.frame.origin;
    const CFTimeInterval duration = 0.3;
    CFTimeInterval start = CACurrentMediaTime();
    __weak typeof(self) weakSelf = self;
    NSTimer *timer = [NSTimer timerWithTimeInterval:1.0 / 120.0 repeats:YES block:^(NSTimer *t) {
        MSQuickCaptureController *strongSelf = weakSelf;
        if (!strongSelf) { [t invalidate]; return; }
        CGFloat p = (CGFloat)((CACurrentMediaTime() - start) / duration);
        if (p >= 1.0) {
            [t invalidate];
            strongSelf.shakeTimer = nil;
            [strongSelf.panel setFrameOrigin:strongSelf.shakeBase];
            return;
        }
        CGFloat offset = 9.0 * (1.0 - p) * sin(p * M_PI * 6.0);
        [strongSelf.panel setFrameOrigin:NSMakePoint(strongSelf.shakeBase.x + offset, strongSelf.shakeBase.y)];
    }];
    [[NSRunLoop mainRunLoop] addTimer:timer forMode:NSRunLoopCommonModes];
    self.shakeTimer = timer;
}

- (void)resetAfterSubmit {
    self.textView.string = @"";
    [self.textView setNeedsDisplay:YES];
    [self clearDrafts];
    self.succeeded = NO;
    self.submitting = NO;
    self.submitBtn.succeeded = NO;
    [self resetStatus];
    [self applyLayoutAnimated:NO];
    [self updateSubmitState];
}

- (void)submitCapture {
    if (self.submitting || self.succeeded) return;
    NSString *text = self.textView.string ?: @"";
    NSString *trimmed = [text stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    if (trimmed.length == 0 && self.drafts.count == 0) {
        [self setStatus:@"请输入内容或粘贴截图" error:YES];
        [self shakePanel];
        return;
    }

    NSMutableArray *imgs = [NSMutableArray arrayWithCapacity:self.drafts.count];
    for (MSImageDraft *d in self.drafts) {
        [imgs addObject:@{@"base64": d.dataURL}];
    }
    BOOL today = self.pickToday;
    NSDictionary *payload = @{
        @"dateChoice": today ? @"today" : @"tomorrow",
        @"text": text,
        @"images": imgs
    };

    NSError *jsonErr = nil;
    NSData *jsonData = [NSJSONSerialization dataWithJSONObject:payload options:0 error:&jsonErr];
    if (!jsonData || jsonErr) {
        [self setStatus:@"无法序列化内容" error:YES];
        return;
    }
    NSString *jsonStr = [[NSString alloc] initWithData:jsonData encoding:NSUTF8StringEncoding];
    self.submitting = YES;

    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        char *errMsg = mornstackQuickCaptureSubmit(jsonStr.UTF8String);
        NSString *errString = nil;
        if (errMsg != NULL) {
            errString = [NSString stringWithUTF8String:errMsg] ?: @"添加失败";
            free(errMsg);
        }
        dispatch_async(dispatch_get_main_queue(), ^{
            self.submitting = NO;
            if (errString) {
                [self setStatus:errString error:YES];
                return;
            }
            NSString *success = today ? @"已收集到今日" : @"已收集到明日";
            void (^finish)(void) = ^{
                if ([self isPanelPinned]) {
                    [self resetAfterSubmit];
                    [self setStatus:success error:NO];
                } else {
                    [self hidePanelWithCompletion:^{
                        if (!self.isShowing) {
                            [self resetAfterSubmit];
                        }
                    }];
                }
            };
            if ([self isPanelPinned]) {
                finish();
                return;
            }
            self.succeeded = YES;
            self.submitBtn.succeeded = YES;
            self.submitBtn.enabled = NO;
            self.statusLabel.stringValue = success;
            self.statusLabel.textColor = msHex(0x09090B, 1.0);
            self.submitting = YES; // block re-submits until the reset below
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.45 * NSEC_PER_SEC)), dispatch_get_main_queue(), finish);
        });
    });
}

@end

#pragma mark - C API

void mornstackStartAccessory(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!gController) {
            gController = [[MSQuickCaptureController alloc] init];
            [gController setupStatusItem];
        }
        if (!gHotKeyHandlerRef) {
            EventTypeSpec eventType;
            eventType.eventClass = kEventClassKeyboard;
            eventType.eventKind = kEventHotKeyPressed;
            InstallApplicationEventHandler(&msHotKeyHandler, 1, &eventType, NULL, &gHotKeyHandlerRef);
        }
        if (!gHotKeyRef) {
            EventHotKeyID hotKeyID;
            hotKeyID.signature = 'MRNS';
            hotKeyID.id = 1;
            // Cmd + Shift + M
            RegisterEventHotKey(kVK_ANSI_M, cmdKey | shiftKey, hotKeyID, GetApplicationEventTarget(), 0, &gHotKeyRef);
        }
    });
}

void mornstackStopAccessory(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gHotKeyRef) {
            UnregisterEventHotKey(gHotKeyRef);
            gHotKeyRef = NULL;
        }
        if (gHotKeyHandlerRef) {
            RemoveEventHandler(gHotKeyHandlerRef);
            gHotKeyHandlerRef = NULL;
        }
        if (gController.statusItem) {
            [[NSStatusBar systemStatusBar] removeStatusItem:gController.statusItem];
            gController.statusItem = nil;
        }
        if (gController.panel) {
            [gController.panel orderOut:nil];
            gController.panel = nil;
        }
        gController = nil;
    });
}

void mornstackToggleQuickCapture(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [gController togglePanel];
    });
}
