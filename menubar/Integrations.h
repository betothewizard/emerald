#pragma once
#import <Foundation/Foundation.h>

@interface CLIIntegration : NSObject
@property(nonatomic, readonly) NSString *name;
@property(nonatomic, readonly) NSString *config;
@property(nonatomic, readonly) BOOL detected;
@property(nonatomic, readonly) BOOL installed;
@property(nonatomic, readonly) BOOL tracksActivity;
+ (NSArray<CLIIntegration *> *)providersAtHome:(NSString *)home
                                   environment:(NSDictionary *)env;
- (NSString *)installSoundHelper:(NSString *)resources;
- (NSString *)setEnabled:(BOOL)enabled resources:(NSString *)resources;
@end
