#pragma once
#import <Foundation/Foundation.h>

@interface T3Reader : NSObject
@property(nonatomic, readonly) NSArray<NSDictionary *> *threads;
- (NSArray *)sample:(NSString *)path;
@end

@interface AgentMonitor : NSObject
- (void)start:(void (^)(NSDictionary *summary))receive;
- (void)stop;
@end
