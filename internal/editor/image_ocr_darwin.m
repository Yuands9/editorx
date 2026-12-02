#import <Vision/Vision.h>
#import <CoreGraphics/CoreGraphics.h>

void *editorOCRRequest(void) {
    @autoreleasepool {
        VNRecognizeTextRequest *request = [[VNRecognizeTextRequest alloc] init];
        request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
        request.recognitionLanguages = @[@"zh-Hans", @"en-US"];
        return request;
    }
}
void editorCancelOCR(void *request) { @autoreleasepool { [(VNRequest *)request cancel]; } }
void editorReleaseOCR(void *request) { @autoreleasepool { [(VNRequest *)request release]; } }
char *editorOCR(void *request, const unsigned char *pixels, int width, int height, int *failed) {
    @autoreleasepool {
        CGColorSpaceRef color = CGColorSpaceCreateDeviceGray();
        CGDataProviderRef provider = CGDataProviderCreateWithData(NULL, pixels, (size_t)width * height, NULL);
        CGImageRef image = CGImageCreate(width,height,8,8,width,color,(CGBitmapInfo)kCGImageAlphaNone,
                                         provider,NULL,false,kCGRenderingIntentDefault);
        CGDataProviderRelease(provider);
        CGColorSpaceRelease(color);
        if (!image) { *failed = 1; return NULL; }
        VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:image options:@{}];
        NSError *error = nil;
        BOOL ok = [handler performRequests:@[(VNRequest *)request] error:&error];
        [handler release];
        CGImageRelease(image);
        if (!ok) { *failed = 1; return strdup(error.localizedDescription.UTF8String ?: "Vision"); }
        NSMutableString *text = [NSMutableString string];
        for (VNRecognizedTextObservation *obs in [(VNRecognizeTextRequest *)request results]) {
            NSString *line = [obs topCandidates:1].firstObject.string;
            if (!line) continue;
            if (text.length) [text appendString:@"\n"];
            [text appendString:line];
            if ([text lengthOfBytesUsingEncoding:NSUTF8StringEncoding] > 256*1024) {
                *failed = 1; return strdup("文字超过 256 KiB");
            }
        }
        return strdup(text.UTF8String ?: "");
    }
}
