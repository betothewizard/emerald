#pragma once
#import <Cocoa/Cocoa.h>

// Optional overlay for the lifetime of one pair of notch panels.
@interface NotchSpace : NSObject
- (instancetype)initWithPanel:(NSPanel *)panel shadow:(NSPanel *)shadow;
@end
